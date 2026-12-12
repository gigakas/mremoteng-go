package ssh

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/pkg/sftp"
	cryptossh "golang.org/x/crypto/ssh"
)

// ErrVerifyUnavailable means the server cannot compute SHA-256 sums, so a
// transfer cannot be verified; it is not a sign that the copy is damaged.
var ErrVerifyUnavailable = errors.New("verify: the server has no sha256sum command")

// errVerifyNothingChecked means the tree held entries but none of them was
// hashed. Returning an empty report as a success would claim a verification
// that never happened.
var errVerifyNothingChecked = errors.New("verify: no files were checked")

// VerifyReport summarizes a checksum comparison between a local path and its
// remote counterpart.
type VerifyReport struct {
	Files      int
	Bytes      int64
	Mismatched []string
}

// OK reports whether every compared file matched.
func (r VerifyReport) OK() bool { return len(r.Mismatched) == 0 }

// Verify compares the SHA-256 of localPath with remotePath after an upload. The
// local side decides which files are compared, because every file under it was
// copied; a remote file that is extra is not part of the copy. The root is
// resolved first so a symlinked directory is walked like Upload walks it, and
// symlinked files are hashed like Upload copies them.
func (r *RemoteFiles) Verify(ctx context.Context, localPath, remotePath string) (VerifyReport, error) {
	return verifyPaths(ctx, localPath, remotePath, func(remote string) (string, error) {
		return remoteSHA256(ctx, r.client, remote)
	})
}

// VerifyDownload compares the SHA-256 of a downloaded tree with its remote
// source. The remote side decides which files are compared, because the local
// folder may already hold unrelated files that a download must not fail on.
func (r *RemoteFiles) VerifyDownload(ctx context.Context, localPath, remotePath string) (VerifyReport, error) {
	return verifyRemoteTree(ctx, localPath, remotePath, func(remote string) (string, error) {
		return remoteSHA256(ctx, r.client, remote)
	}, func(root string, visit func(rel string, size int64) error) error {
		return walkRemoteTree(r.sftp, root, visit)
	})
}

// verifyPaths walks the local side and compares each file with the sum that
// hashRemote reports for the matching remote path.
func verifyPaths(ctx context.Context, localPath, remotePath string, hashRemote func(string) (string, error)) (VerifyReport, error) {
	root, err := filepath.EvalSymlinks(localPath)
	if err != nil {
		return VerifyReport{}, fmt.Errorf("verify: resolve %s: %w", localPath, err)
	}
	info, err := os.Stat(root)
	if err != nil {
		return VerifyReport{}, fmt.Errorf("verify: stat %s: %w", localPath, err)
	}
	collector := &verifyCollector{ctx: ctx, hashRemote: hashRemote}
	if !info.IsDir() {
		err := collector.compare(root, remotePath, info.Size())
		return collector.report, err
	}
	sawFile := false
	err = filepath.WalkDir(root, func(local string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		sawFile = true
		rel, err := filepath.Rel(root, local)
		if err != nil {
			return err
		}
		size, regular, err := verifyFileSize(local, entry)
		if err != nil || !regular {
			return err
		}
		return collector.compare(local, path.Join(remotePath, filepath.ToSlash(rel)), size)
	})
	if err != nil {
		return collector.report, err
	}
	return collector.finish(sawFile)
}

// verifyRemoteTree lists the remote tree and compares every listed file with
// its local copy, so local files outside the transfer are ignored.
func verifyRemoteTree(ctx context.Context, localPath, remotePath string, hashRemote func(string) (string, error), list remoteFileList) (VerifyReport, error) {
	collector := &verifyCollector{ctx: ctx, hashRemote: hashRemote}
	sawFile := false
	err := list(remotePath, func(rel string, size int64) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		sawFile = true
		local, remote := localPath, remotePath
		if rel != "" {
			local = filepath.Join(localPath, filepath.FromSlash(rel))
			remote = path.Join(remotePath, rel)
		}
		return collector.compare(local, remote, size)
	})
	if err != nil {
		return collector.report, err
	}
	return collector.finish(sawFile)
}

// remoteFileList visits every file below root, reporting its slash-separated
// path relative to root and its size. An empty relative path names root itself.
type remoteFileList func(root string, visit func(rel string, size int64) error) error

// verifyCollector compares files and accumulates the report.
type verifyCollector struct {
	ctx        context.Context
	hashRemote func(string) (string, error)
	report     VerifyReport
}

// compare hashes one local file and its remote counterpart.
func (c *verifyCollector) compare(local, remote string, size int64) error {
	localSum, err := localSHA256(c.ctx, local)
	if err != nil {
		return err
	}
	remoteSum, err := c.hashRemote(remote)
	if err != nil {
		return err
	}
	c.report.Files++
	c.report.Bytes += size
	if localSum != remoteSum {
		c.report.Mismatched = append(c.report.Mismatched, remote)
	}
	return nil
}

// finish rejects an empty comparison of a tree that did contain entries, which
// is what an unresolved link or a skipped file set would look like.
func (c *verifyCollector) finish(sawFile bool) (VerifyReport, error) {
	if c.report.Files == 0 && sawFile {
		return c.report, errVerifyNothingChecked
	}
	return c.report, nil
}

// verifyFileSize reports the size of a file entry. For a symlink it follows the
// link, mirroring Upload, which copies the target's content; a link to a
// directory is not copied as a file and is reported as not regular.
func verifyFileSize(local string, entry fs.DirEntry) (int64, bool, error) {
	if entry.Type()&fs.ModeSymlink == 0 {
		info, err := entry.Info()
		if err != nil {
			return 0, false, err
		}
		return info.Size(), true, nil
	}
	info, err := os.Stat(local)
	if err != nil {
		return 0, false, fmt.Errorf("verify: resolve %s: %w", local, err)
	}
	if !info.Mode().IsRegular() {
		return 0, false, nil
	}
	return info.Size(), true, nil
}

// walkRemoteTree visits every file below root over SFTP. The root is stat'ed,
// which follows a link the way Download does; deeper links are visited as
// files, which is how downloadTree copies them.
func walkRemoteTree(client *sftp.Client, root string, visit func(rel string, size int64) error) error {
	info, err := client.Stat(root)
	if err != nil {
		return fmt.Errorf("verify: stat %s: %w", root, err)
	}
	if !info.IsDir() {
		return visit("", info.Size())
	}
	return walkRemoteDir(client, root, "", visit)
}

// walkRemoteDir visits the files of one remote directory and recurses into its
// subdirectories.
func walkRemoteDir(client *sftp.Client, dir, rel string, visit func(string, int64) error) error {
	infos, err := client.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("verify: list %s: %w", dir, err)
	}
	for _, info := range infos {
		name := info.Name()
		if name == "." || name == ".." {
			continue
		}
		child, childRel := path.Join(dir, name), path.Join(rel, name)
		if info.IsDir() {
			if err := walkRemoteDir(client, child, childRel, visit); err != nil {
				return err
			}
			continue
		}
		if err := visit(childRel, info.Size()); err != nil {
			return err
		}
	}
	return nil
}

// localSHA256 hashes a local file, stopping early when ctx is cancelled.
func localSHA256(ctx context.Context, name string) (string, error) {
	file, err := os.Open(name)
	if err != nil {
		return "", fmt.Errorf("verify: open %s: %w", name, err)
	}
	defer func() { _ = file.Close() }()
	hash := sha256.New()
	if _, err := io.Copy(hash, cancelableReader{ctx: ctx, reader: file}); err != nil {
		return "", fmt.Errorf("verify: read %s: %w", name, err)
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// remoteSHA256 runs sha256sum on the server for one file.
func remoteSHA256(ctx context.Context, client *cryptossh.Client, remote string) (string, error) {
	session, err := client.NewSession()
	if err != nil {
		return "", fmt.Errorf("verify: open session: %w", err)
	}
	defer func() { _ = session.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = session.Close() })
	defer stop()

	output, err := session.Output("sha256sum -- " + shellQuote(remote))
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		var exit *cryptossh.ExitError
		if errors.As(err, &exit) && exit.ExitStatus() == 127 {
			return "", ErrVerifyUnavailable
		}
		return "", fmt.Errorf("verify: sha256sum %s: %w", remote, err)
	}
	return parseSHA256(string(output))
}

// sha256HexLength is the number of characters a hexadecimal SHA-256 digest has.
const sha256HexLength = 64

// parseSHA256 extracts the digest from sha256sum output. GNU coreutils prefixes
// a line with a backslash and escapes the name when the name holds a backslash
// or a newline, so such a line starts with the marker instead of the digest.
func parseSHA256(output string) (string, error) {
	line := strings.TrimRight(output, "\r\n")
	line = strings.TrimPrefix(line, `\`)
	line = strings.TrimLeft(line, " \t")
	if len(line) < sha256HexLength || !isSHA256Hex(line[:sha256HexLength]) {
		return "", fmt.Errorf("verify: unexpected sha256sum output %q", strings.TrimSpace(output))
	}
	if rest := line[sha256HexLength:]; rest != "" && rest[0] != ' ' && rest[0] != '\t' {
		return "", fmt.Errorf("verify: unexpected sha256sum output %q", strings.TrimSpace(output))
	}
	return strings.ToLower(line[:sha256HexLength]), nil
}

// isSHA256Hex reports whether value consists only of hexadecimal digits.
func isSHA256Hex(value string) bool {
	for _, char := range value {
		if (char < '0' || char > '9') && (char < 'a' || char > 'f') && (char < 'A' || char > 'F') {
			return false
		}
	}
	return true
}

// shellQuote single-quotes a path for a POSIX shell.
func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}
