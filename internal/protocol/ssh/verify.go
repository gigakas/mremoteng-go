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

	cryptossh "golang.org/x/crypto/ssh"
)

// ErrVerifyUnavailable means the server cannot compute SHA-256 sums, so a
// transfer cannot be verified; it is not a sign that the copy is damaged.
var ErrVerifyUnavailable = errors.New("verify: the server has no sha256sum command")

// VerifyReport summarizes a checksum comparison between a local path and its
// remote counterpart.
type VerifyReport struct {
	Files      int
	Bytes      int64
	Mismatched []string
}

// OK reports whether every compared file matched.
func (r VerifyReport) OK() bool { return len(r.Mismatched) == 0 }

// Verify compares the SHA-256 of localPath with remotePath (file or tree) by
// asking the server to hash its copy, so no file is read back over the network.
func (r *RemoteFiles) Verify(ctx context.Context, localPath, remotePath string) (VerifyReport, error) {
	return verifyPaths(ctx, localPath, remotePath, func(remote string) (string, error) {
		return remoteSHA256(ctx, r.client, remote)
	})
}

// verifyPaths walks the local side and compares each file with the sum that
// hashRemote reports for the matching remote path.
func verifyPaths(ctx context.Context, localPath, remotePath string, hashRemote func(string) (string, error)) (VerifyReport, error) {
	var report VerifyReport
	info, err := os.Stat(localPath)
	if err != nil {
		return report, fmt.Errorf("verify: stat %s: %w", localPath, err)
	}
	compare := func(local, remote string, size int64) error {
		localSum, err := localSHA256(ctx, local)
		if err != nil {
			return err
		}
		remoteSum, err := hashRemote(remote)
		if err != nil {
			return err
		}
		report.Files++
		report.Bytes += size
		if localSum != remoteSum {
			report.Mismatched = append(report.Mismatched, remote)
		}
		return nil
	}
	if !info.IsDir() {
		return report, compare(localPath, remotePath, info.Size())
	}
	err = filepath.WalkDir(localPath, func(local string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || !entry.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(localPath, local)
		if err != nil {
			return err
		}
		fileInfo, err := entry.Info()
		if err != nil {
			return err
		}
		return compare(local, path.Join(remotePath, filepath.ToSlash(rel)), fileInfo.Size())
	})
	return report, err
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

// parseSHA256 extracts the digest from sha256sum output.
func parseSHA256(output string) (string, error) {
	fields := strings.Fields(output)
	if len(fields) == 0 || len(fields[0]) != 64 {
		return "", fmt.Errorf("verify: unexpected sha256sum output %q", strings.TrimSpace(output))
	}
	return strings.ToLower(fields[0]), nil
}

// shellQuote single-quotes a path for a POSIX shell.
func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}
