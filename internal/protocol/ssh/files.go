package ssh

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"time"

	"github.com/pkg/sftp"
	cryptossh "golang.org/x/crypto/ssh"
)

// RemoteEntry is one item of a remote directory listing.
type RemoteEntry struct {
	Name     string
	Size     int64
	Mode     fs.FileMode
	Modified time.Time
	IsDir    bool
}

// TransferProgress reports how many bytes a transfer has moved and the total
// size when it is known. A non-positive total means the size was unknown.
type TransferProgress func(done, total int64)

// RemoteFiles is an open SFTP session over SSH.
//
// The browser keeps one for the life of its dialog: re-authenticating on every
// directory change would cost a full handshake per click. The caller owns it and
// must Close it.
type RemoteFiles struct {
	client *cryptossh.Client
	sftp   *sftp.Client
}

// OpenRemoteFiles authenticates and starts the SFTP subsystem.
func OpenRemoteFiles(target Target, options Options) (*RemoteFiles, Result, error) {
	client, result, err := connect(target, options)
	if err != nil {
		return nil, Result{}, err
	}
	sftpClient, err := sftp.NewClient(client, clientOptions()...)
	if err != nil {
		_ = client.Close()
		return nil, Result{}, fmt.Errorf("ssh: start sftp: %w", err)
	}
	return &RemoteFiles{client: client, sftp: sftpClient}, result, nil
}

// Close ends the SFTP subsystem and the SSH connection.
func (r *RemoteFiles) Close() error {
	if r == nil {
		return nil
	}
	if r.sftp != nil {
		_ = r.sftp.Close()
	}
	if r.client != nil {
		return r.client.Close()
	}
	return nil
}

// List returns the entries of one remote directory: subdirectories first, then
// files, each group sorted by name, so the caller only has to keep the path.
func (r *RemoteFiles) List(dir string) ([]RemoteEntry, error) {
	return listDir(r.sftp, dir)
}

// WorkingDir reports the directory the SFTP session starts in, which is the
// remote user's home directory.
func (r *RemoteFiles) WorkingDir() (string, error) {
	dir, err := r.sftp.Getwd()
	if err != nil {
		return "", fmt.Errorf("transfer: working directory: %w", err)
	}
	return dir, nil
}

// Upload copies localPath to remotePath, creating or replacing a file target and
// recreating a directory tree when localPath is a directory. Progress covers
// every byte moved, so a tree reports one running total.
func (r *RemoteFiles) Upload(ctx context.Context, localPath, remotePath string, progress TransferProgress) error {
	info, err := os.Stat(localPath)
	if err != nil {
		return fmt.Errorf("transfer: stat %s: %w", localPath, err)
	}
	if !info.IsDir() {
		return uploadFile(ctx, r.sftp, localPath, remotePath, progress)
	}
	counter := &byteCounter{total: localTreeSize(localPath), progress: progress}
	_, err = uploadTree(ctx, r.sftp, localPath, remotePath, counter, 0)
	return err
}

// Download copies remotePath to localPath, creating or replacing a file target
// and recreating a directory tree when remotePath is a directory.
func (r *RemoteFiles) Download(ctx context.Context, remotePath, localPath string, progress TransferProgress) error {
	info, err := r.sftp.Stat(remotePath)
	if err != nil {
		return fmt.Errorf("transfer: stat %s: %w", remotePath, err)
	}
	if !info.IsDir() {
		return downloadFile(ctx, r.sftp, remotePath, localPath, progress)
	}
	counter := &byteCounter{total: remoteTreeSize(r.sftp, remotePath), progress: progress}
	_, err = downloadTree(ctx, r.sftp, remotePath, localPath, counter, 0)
	return err
}

// MkdirAll creates a remote directory and any missing parent.
func (r *RemoteFiles) MkdirAll(dir string) error {
	if err := r.sftp.MkdirAll(dir); err != nil {
		return fmt.Errorf("transfer: create directory %s: %w", dir, err)
	}
	return nil
}

// RemoveAll deletes a remote file, or a directory with everything inside it.
func (r *RemoteFiles) RemoveAll(target string) error {
	return removeAll(r.sftp, target)
}

// Rename moves a remote file or directory, keeping the target free: SFTP servers
// disagree on whether a rename replaces an existing entry, and replacing one is
// not what the pane's Rename promises.
func (r *RemoteFiles) Rename(from, to string) error {
	return renameRemote(r.sftp, from, to)
}

// renameRemote is the testable core of Rename.
func renameRemote(client *sftp.Client, from, to string) error {
	if _, err := client.Stat(to); err == nil {
		return fmt.Errorf("transfer: rename %s: %s already exists", from, to)
	}
	if err := client.Rename(from, to); err != nil {
		return fmt.Errorf("transfer: rename %s: %w", from, err)
	}
	return nil
}

// removeAll is the testable core of RemoveAll.
func removeAll(client *sftp.Client, target string) error {
	// Lstat, never Stat: following a link would delete the contents of the
	// directory it points to, which was not selected.
	info, err := client.Lstat(target)
	if err != nil {
		return fmt.Errorf("transfer: stat %s: %w", target, err)
	}
	if !info.IsDir() {
		if err := client.Remove(target); err != nil {
			return fmt.Errorf("transfer: delete %s: %w", target, err)
		}
		return nil
	}
	infos, err := client.ReadDir(target)
	if err != nil {
		return fmt.Errorf("transfer: list %s: %w", target, err)
	}
	for _, child := range infos {
		if child.Name() == "." || child.Name() == ".." {
			continue
		}
		if err := removeAll(client, path.Join(target, child.Name())); err != nil {
			return err
		}
	}
	if err := client.RemoveDirectory(target); err != nil {
		return fmt.Errorf("transfer: delete directory %s: %w", target, err)
	}
	return nil
}

// listDir is the testable core of List: it needs only an SFTP client.
func listDir(client *sftp.Client, dir string) ([]RemoteEntry, error) {
	if dir == "" {
		dir = "."
	}
	infos, err := client.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("transfer: list %s: %w", dir, err)
	}
	entries := make([]RemoteEntry, 0, len(infos))
	for _, info := range infos {
		name := info.Name()
		// The SFTP server may report the "." and ".." entries; the browser draws
		// its own parent row, so they are noise here.
		if name == "." || name == ".." {
			continue
		}
		isDir := info.IsDir()
		if info.Mode()&fs.ModeSymlink != 0 {
			// Follow the link once: a symlink to a directory should be navigable.
			if target, statErr := client.Stat(path.Join(dir, name)); statErr == nil {
				isDir = target.IsDir()
				info = target
			}
		}
		entries = append(entries, RemoteEntry{
			Name:     name,
			Size:     info.Size(),
			Mode:     info.Mode(),
			Modified: info.ModTime(),
			IsDir:    isDir,
		})
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		return entries[i].Name < entries[j].Name
	})
	return entries, nil
}

// uploadFile streams one local file to the remote path.
func uploadFile(ctx context.Context, client *sftp.Client, localPath, remotePath string, progress TransferProgress) (err error) {
	started := time.Now()
	defer func() { traceTransfer("upload", remotePath, started, err) }()
	source, err := os.Open(localPath)
	if err != nil {
		return fmt.Errorf("transfer: open %s: %w", localPath, err)
	}
	defer func() { _ = source.Close() }()

	info, err := source.Stat()
	if err != nil {
		return fmt.Errorf("transfer: stat %s: %w", localPath, err)
	}

	destination, target, err := createRemotePart(client, remotePath)
	if err != nil {
		return fmt.Errorf("transfer: create %s: %w", remotePath, err)
	}
	part := destination.Name()

	// ReadFromWithConcurrency (not io.Copy or ReadFrom) is required: ReadFrom
	// only goes concurrent when the reader exposes its size, which the progress
	// and cancel wrappers hide, so it would silently fall back to serial writes.
	reader := io.Reader(cancelableReader{ctx: ctx, reader: source, limit: limiterFrom(ctx)})
	if progress != nil {
		reader = &progressReader{reader: reader, total: info.Size(), progress: progress}
	}
	if _, err := destination.ReadFromWithConcurrency(reader, transferConcurrency()); err != nil {
		_ = destination.Close()
		return fmt.Errorf("transfer: write %s: %w%s", remotePath, err, partialNote(part, client.Remove(part)))
	}
	if err := destination.Close(); err != nil {
		return fmt.Errorf("transfer: close %s: %w%s", remotePath, err, partialNote(part, client.Remove(part)))
	}
	if err := commitRemote(client, part, target); err != nil {
		return fmt.Errorf("transfer: replace %s: %w%s", remotePath, err, partialNote(part, client.Remove(part)))
	}
	return nil
}

// downloadFile streams one remote file into the local path.
func downloadFile(ctx context.Context, client *sftp.Client, remotePath, localPath string, progress TransferProgress) (err error) {
	started := time.Now()
	defer func() { traceTransfer("download", remotePath, started, err) }()
	source, err := client.Open(remotePath)
	if err != nil {
		return fmt.Errorf("transfer: open %s: %w", remotePath, err)
	}
	defer func() { _ = source.Close() }()

	info, err := source.Stat()
	if err != nil {
		return fmt.Errorf("transfer: stat %s: %w", remotePath, err)
	}

	destination, target, err := createLocalPart(localPath)
	if err != nil {
		return fmt.Errorf("transfer: create %s: %w", localPath, err)
	}
	part := destination.Name()

	// WriteTo (not io.Copy) lets pkg/sftp pipeline concurrent read requests.
	writer := io.Writer(cancelableWriter{ctx: ctx, writer: destination, limit: limiterFrom(ctx)})
	if progress != nil {
		writer = &progressWriter{writer: writer, total: info.Size(), progress: progress}
	}
	if _, err := source.WriteTo(writer); err != nil {
		_ = destination.Close()
		return fmt.Errorf("transfer: write %s: %w%s", localPath, err, partialNote(part, os.Remove(part)))
	}
	if err := destination.Close(); err != nil {
		return fmt.Errorf("transfer: close %s: %w%s", localPath, err, partialNote(part, os.Remove(part)))
	}
	if err := os.Rename(part, target); err != nil {
		return fmt.Errorf("transfer: replace %s: %w%s", localPath, err, partialNote(part, os.Remove(part)))
	}
	return nil
}

// byteCounter turns per-file progress into one running total for a tree.
type byteCounter struct {
	total    int64
	progress TransferProgress
}

// wrap reports the progress of one file starting after moved bytes.
func (c *byteCounter) wrap(moved int64) TransferProgress {
	if c.progress == nil {
		return nil
	}
	return func(done, _ int64) { c.progress(moved+done, c.total) }
}

// localTreeSize sums the regular files under dir.
func localTreeSize(dir string) int64 {
	var total int64
	_ = filepath.WalkDir(dir, func(_ string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return nil
		}
		if info, infoErr := entry.Info(); infoErr == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}

// remoteTreeSize sums the regular files under dir over SFTP.
func remoteTreeSize(client *sftp.Client, dir string) int64 {
	infos, err := client.ReadDir(dir)
	if err != nil {
		return 0
	}
	var total int64
	for _, info := range infos {
		if info.IsDir() {
			total += remoteTreeSize(client, path.Join(dir, info.Name()))
			continue
		}
		total += info.Size()
	}
	return total
}

// uploadTree recreates localDir under remoteDir and returns the bytes moved.
func uploadTree(ctx context.Context, client *sftp.Client, localDir, remoteDir string, counter *byteCounter, moved int64) (int64, error) {
	if err := client.MkdirAll(remoteDir); err != nil {
		return moved, fmt.Errorf("transfer: create directory %s: %w", remoteDir, err)
	}
	items, err := os.ReadDir(localDir)
	if err != nil {
		return moved, fmt.Errorf("transfer: read %s: %w", localDir, err)
	}
	for _, item := range items {
		if err := ctx.Err(); err != nil {
			return moved, err
		}
		local := filepath.Join(localDir, item.Name())
		remote := path.Join(remoteDir, item.Name())
		if item.IsDir() {
			moved, err = uploadTree(ctx, client, local, remote, counter, moved)
			if err != nil {
				return moved, err
			}
			continue
		}
		var size int64
		if info, infoErr := item.Info(); infoErr == nil {
			size = info.Size()
		}
		if err := uploadFile(ctx, client, local, remote, counter.wrap(moved)); err != nil {
			return moved, err
		}
		moved += size
	}
	return moved, nil
}

// downloadTree recreates remoteDir under localDir and returns the bytes moved.
func downloadTree(ctx context.Context, client *sftp.Client, remoteDir, localDir string, counter *byteCounter, moved int64) (int64, error) {
	if err := os.MkdirAll(localDir, 0o755); err != nil {
		return moved, fmt.Errorf("transfer: create directory %s: %w", localDir, err)
	}
	infos, err := client.ReadDir(remoteDir)
	if err != nil {
		return moved, fmt.Errorf("transfer: list %s: %w", remoteDir, err)
	}
	for _, info := range infos {
		if err := ctx.Err(); err != nil {
			return moved, err
		}
		name := info.Name()
		if name == "." || name == ".." {
			continue
		}
		remote := path.Join(remoteDir, name)
		local := filepath.Join(localDir, name)
		if info.IsDir() {
			moved, err = downloadTree(ctx, client, remote, local, counter, moved)
			if err != nil {
				return moved, err
			}
			continue
		}
		if err := downloadFile(ctx, client, remote, local, counter.wrap(moved)); err != nil {
			return moved, err
		}
		moved += info.Size()
	}
	return moved, nil
}

// cancelableReader stops a copy at the next read once its context is done, which
// is what makes the Stop button prompt instead of waiting for the whole file.
type cancelableReader struct {
	ctx    context.Context
	reader io.Reader
	limit  *rateLimiter
}

func (c cancelableReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := c.reader.Read(p)
	if waitErr := c.limit.wait(c.ctx, n); waitErr != nil {
		return n, waitErr
	}
	return n, err
}

// progressInterval caps how often the progress callback fires, so a fast
// transfer does not flood the UI thread with one update per packet.
const progressInterval = 100 * time.Millisecond

// throttle reports done/total at most every progressInterval and always when
// the transfer completes.
type throttle struct {
	last     time.Time
	progress TransferProgress
}

func (t *throttle) report(done, total int64) {
	now := time.Now()
	if done < total && now.Sub(t.last) < progressInterval {
		return
	}
	t.last = now
	t.progress(done, total)
}

// progressWriter reports the running byte count as data is written.
type progressWriter struct {
	writer   io.Writer
	done     int64
	total    int64
	progress TransferProgress
	throttle throttle
}

func (w *progressWriter) Write(p []byte) (int, error) {
	n, err := w.writer.Write(p)
	w.done += int64(n)
	w.throttle.progress = w.progress
	w.throttle.report(w.done, w.total)
	return n, err
}

// progressReader reports the running byte count as data is read.
type progressReader struct {
	reader   io.Reader
	done     int64
	total    int64
	progress TransferProgress
	throttle throttle
}

func (r *progressReader) Read(p []byte) (int, error) {
	n, err := r.reader.Read(p)
	r.done += int64(n)
	r.throttle.progress = r.progress
	r.throttle.report(r.done, r.total)
	return n, err
}

// cancelableWriter stops writing once the context is done.
type cancelableWriter struct {
	ctx    context.Context
	writer io.Writer
	limit  *rateLimiter
}

func (c cancelableWriter) Write(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := c.writer.Write(p)
	if waitErr := c.limit.wait(c.ctx, n); waitErr != nil {
		return n, waitErr
	}
	return n, err
}

// partialNote tells the user what became of the incomplete copy after a failure:
// it is removed, so a half-written file is never mistaken for a good one.
func partialNote(part string, removeErr error) string {
	if removeErr == nil || errors.Is(removeErr, os.ErrNotExist) {
		return " (incomplete file removed)"
	}
	return " (could not remove the incomplete file " + part + ": " + removeErr.Error() + ")"
}

// defaultConcurrency is how many 32 KB requests one transfer keeps in flight.
// Sixty-four (2 MB) is the pkg/sftp default and the value with which a download
// reached 6 MB/s over a 60 ms link; sixteen was measured to starve a tunnel
// whose server answers each read slowly, because the throughput of a slow-reply
// link is requests in flight times 32 KB over the reply time.
const defaultConcurrency = 64

// concurrencyEnv overrides defaultConcurrency, to find out which value a given
// link or tunnel tolerates without rebuilding the application.
const concurrencyEnv = "MREMOTENG_SFTP_CONCURRENCY"

// transferConcurrency returns the requests kept in flight per file.
func transferConcurrency() int {
	if value, err := strconv.Atoi(os.Getenv(concurrencyEnv)); err == nil && value >= 1 && value <= 128 {
		return value
	}
	return defaultConcurrency
}

// traceTransfer records the end of one file copy in the diagnostics log.
func traceTransfer(kind, remotePath string, started time.Time, err error) {
	outcome := "ok"
	if err != nil {
		outcome = "failed: " + err.Error()
	}
	trace.printf("event %s %s concurrency=%d took=%s %s", kind, remotePath, transferConcurrency(), time.Since(started).Round(time.Millisecond), outcome)
}

// clientOptions tunes SFTP throughput: many 32 KB requests in
// flight hide the round-trip latency that a serial copy pays per packet.
func clientOptions() []sftp.ClientOption {
	return []sftp.ClientOption{
		sftp.UseConcurrentWrites(true),
		sftp.MaxConcurrentRequestsPerFile(transferConcurrency()),
	}
}

// ParentDir returns the directory above remotePath, stopping at the root.
func ParentDir(remotePath string) string {
	cleaned := path.Clean(remotePath)
	if cleaned == "/" || cleaned == "." {
		return "/"
	}
	parent := path.Dir(cleaned)
	if parent == "." {
		return "/"
	}
	return parent
}

// JoinRemote joins a directory and a name without letting the name escape the
// directory, which is what a listing entry needs when it is opened.
func JoinRemote(dir, name string) string {
	if name == "" || name == "." {
		return path.Clean(dir)
	}
	if path.IsAbs(name) {
		return path.Clean(name)
	}
	return path.Join(dir, name)
}
