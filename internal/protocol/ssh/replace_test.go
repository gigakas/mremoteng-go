package ssh

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeTestFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatalf("chmod %s: %v", path, err)
	}
}

// assertFile checks the content and permissions of path and that no temporary
// copy was left next to it.
func assertFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if string(data) != content {
		t.Errorf("%s holds %d bytes %.40q, want %.40q", path, len(data), data, content)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	if info.Mode().Perm() != mode {
		t.Errorf("%s mode = %v, want %v", path, info.Mode().Perm(), mode)
	}
	assertNoParts(t, filepath.Dir(path))
}

func assertNoParts(t *testing.T, dir string) {
	t.Helper()
	left, err := filepath.Glob(filepath.Join(dir, partPrefix+"*"))
	if err != nil || len(left) != 0 {
		t.Errorf("temporary copies left behind: %v (%v)", left, err)
	}
}

func assertLink(t *testing.T, path string) {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("%s is no longer a symlink (%v)", path, err)
	}
}

func cancelled() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}

func TestRemoveAll_SymlinkToDirectory_KeepsTheTarget(t *testing.T) {
	root := t.TempDir()
	kept := filepath.Join(root, "keep", "precious")
	writeTestFile(t, kept, "x", 0o644)
	doomed := filepath.Join(root, "doomed")
	writeTestFile(t, filepath.Join(doomed, "own"), "y", 0o644)
	if err := os.Symlink(filepath.Dir(kept), filepath.Join(doomed, "link")); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	client := newTestSFTP(t, root)

	if err := removeAll(client, doomed); err != nil {
		t.Fatalf("removeAll: %v", err)
	}
	if _, err := os.Lstat(doomed); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("doomed tree still exists: %v", err)
	}
	assertFile(t, kept, "x", 0o644)
}

func TestRemoveAll_SymlinkItself_RemovesOnlyTheLink(t *testing.T) {
	root := t.TempDir()
	kept := filepath.Join(root, "keep", "precious")
	writeTestFile(t, kept, "x", 0o644)
	link := filepath.Join(root, "link")
	if err := os.Symlink(filepath.Dir(kept), link); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	if err := removeAll(newTestSFTP(t, root), link); err != nil {
		t.Fatalf("removeAll: %v", err)
	}
	if _, err := os.Lstat(link); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("link still exists: %v", err)
	}
	assertFile(t, kept, "x", 0o644)
}

func TestDownloadFile_CancelledOverExistingFile_KeepsIt(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "f"), "new", 0o644)
	local := filepath.Join(t.TempDir(), "f")
	writeTestFile(t, local, "previous good copy", 0o600)

	err := downloadFile(cancelled(), newTestSFTP(t, root), "f", local, nil)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	assertFile(t, local, "previous good copy", 0o600)
}

func TestUploadFile_CancelledOverExistingFile_KeepsIt(t *testing.T) {
	root := t.TempDir()
	local := filepath.Join(t.TempDir(), "f")
	writeTestFile(t, local, strings.Repeat("n", 4<<20), 0o644)
	remote := filepath.Join(root, "f")
	writeTestFile(t, remote, "previous good copy", 0o600)
	ctx, cancel := context.WithTimeout(WithRateLimit(context.Background(), 2<<20), 300*time.Millisecond)
	defer cancel()

	err := uploadFile(ctx, newTestSFTP(t, root), local, remote, nil)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v, want context.DeadlineExceeded", err)
	}
	assertFile(t, remote, "previous good copy", 0o600)
}

func TestDownloadFile_OverExistingFile_ReplacesContentAndKeepsMode(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "f"), "new", 0o644)
	local := filepath.Join(t.TempDir(), "f")
	writeTestFile(t, local, "a much longer previous copy", 0o750)

	if err := downloadFile(context.Background(), newTestSFTP(t, root), "f", local, nil); err != nil {
		t.Fatalf("downloadFile: %v", err)
	}
	assertFile(t, local, "new", 0o750)
}

func TestUploadFile_OverExistingFile_ReplacesContentAndKeepsMode(t *testing.T) {
	root := t.TempDir()
	local := filepath.Join(t.TempDir(), "f")
	writeTestFile(t, local, "new", 0o644)
	remote := filepath.Join(root, "f")
	writeTestFile(t, remote, "a much longer previous copy", 0o750)

	if err := uploadFile(context.Background(), newTestSFTP(t, root), local, remote, nil); err != nil {
		t.Fatalf("uploadFile: %v", err)
	}
	assertFile(t, remote, "new", 0o750)
}

func TestDownloadFile_SymlinkTarget_WritesThroughTheLink(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "f"), "new", 0o644)
	dir := t.TempDir()
	real, link := filepath.Join(dir, "real"), filepath.Join(dir, "link")
	writeTestFile(t, real, "old", 0o644)
	if err := os.Symlink("real", link); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	if err := downloadFile(context.Background(), newTestSFTP(t, root), "f", link, nil); err != nil {
		t.Fatalf("downloadFile: %v", err)
	}
	assertLink(t, link)
	assertFile(t, real, "new", 0o644)
}

func TestUploadFile_SymlinkTarget_WritesThroughTheLink(t *testing.T) {
	root := t.TempDir()
	local := filepath.Join(t.TempDir(), "f")
	writeTestFile(t, local, "new", 0o644)
	real, link := filepath.Join(root, "real"), filepath.Join(root, "link")
	writeTestFile(t, real, "old", 0o644)
	if err := os.Symlink("real", link); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	if err := uploadFile(context.Background(), newTestSFTP(t, root), local, link, nil); err != nil {
		t.Fatalf("uploadFile: %v", err)
	}
	assertLink(t, link)
	assertFile(t, real, "new", 0o644)
}

func TestCopyFile_ReadOnlyTarget_IsRefused(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write read-only files")
	}
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "f"), "new", 0o644)
	local := filepath.Join(t.TempDir(), "f")
	writeTestFile(t, local, "protected", 0o400)
	remote := filepath.Join(root, "protected")
	writeTestFile(t, remote, "protected", 0o400)
	client := newTestSFTP(t, root)

	if err := downloadFile(context.Background(), client, "f", local, nil); err == nil {
		t.Error("download replaced a read-only local file")
	}
	if err := uploadFile(context.Background(), client, filepath.Join(root, "f"), remote, nil); err == nil {
		t.Error("upload replaced a read-only remote file")
	}
	assertFile(t, local, "protected", 0o400)
	assertFile(t, remote, "protected", 0o400)
}

func TestSwapRemote_ExistingTarget_IsReplaced(t *testing.T) {
	root := t.TempDir()
	part, target := filepath.Join(root, partPrefix+"test"), filepath.Join(root, "f")
	writeTestFile(t, part, "new", 0o644)
	writeTestFile(t, target, "old", 0o644)

	if err := swapRemote(newTestSFTP(t, root), part, target); err != nil {
		t.Fatalf("swapRemote: %v", err)
	}
	assertFile(t, target, "new", 0o644)
}

func TestSwapRemote_MissingPart_KeepsTheTarget(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "f")
	writeTestFile(t, target, "old", 0o644)

	if err := swapRemote(newTestSFTP(t, root), filepath.Join(root, "absent"), target); err == nil {
		t.Fatal("swapRemote reported no error without a part file")
	}
	assertFile(t, target, "old", 0o644)
}
