package ssh

import (
	"bytes"
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pkg/sftp"
)

// newConcurrentSFTP is newTestSFTP with the production client options.
func newConcurrentSFTP(t *testing.T, root string) *sftp.Client {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		s, err := sftp.NewServer(c, sftp.WithServerWorkingDirectory(root))
		if err != nil {
			return
		}
		_ = s.Serve()
	}()
	conn, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	client, err := sftp.NewClientPipe(conn, conn, clientOptions()...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func TestUploadDownload_ConcurrentClientLargeFile_CompletesWithoutHanging(t *testing.T) {
	root := t.TempDir()
	local := filepath.Join(t.TempDir(), "big.bin")
	data := bytes.Repeat([]byte("0123456789abcdef"), 1<<20) // 16 MiB
	_ = os.WriteFile(local, data, 0o644)
	client := newConcurrentSFTP(t, root)
	done := make(chan error, 1)
	go func() {
		err := uploadFile(context.Background(), client, local, filepath.Join(root, "big.bin"), func(int64, int64) {})
		if err == nil {
			err = downloadFile(context.Background(), client, filepath.Join(root, "big.bin"), filepath.Join(t.TempDir(), "d.bin"), func(int64, int64) {})
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(60 * time.Second):
		t.Fatal("transfer hung")
	}
	got, _ := os.ReadFile(filepath.Join(root, "big.bin"))
	if !bytes.Equal(got, data) {
		t.Fatal("content differs")
	}
}

func TestUploadFile_CancelledMidway_RemovesTheIncompleteRemoteFile(t *testing.T) {
	root := t.TempDir()
	local := filepath.Join(t.TempDir(), "big.bin")
	if err := os.WriteFile(local, bytes.Repeat([]byte("x"), 8<<20), 0o644); err != nil {
		t.Fatal(err)
	}
	client := newConcurrentSFTP(t, root)
	ctx, cancel := context.WithTimeout(WithRateLimit(context.Background(), 2<<20), 300*time.Millisecond)
	defer cancel()
	err := uploadFile(ctx, client, local, filepath.Join(root, "big.bin"), nil)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want context.DeadlineExceeded", err)
	}
	if _, statErr := os.Stat(filepath.Join(root, "big.bin")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("incomplete remote file still exists (stat err = %v)", statErr)
	}
}

func TestDownloadFile_CancelledMidway_RemovesTheIncompleteLocalFile(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "big.bin"), bytes.Repeat([]byte("x"), 8<<20), 0o644); err != nil {
		t.Fatal(err)
	}
	client := newConcurrentSFTP(t, root)
	target := filepath.Join(t.TempDir(), "big.bin")
	ctx, cancel := context.WithTimeout(WithRateLimit(context.Background(), 2<<20), 300*time.Millisecond)
	defer cancel()
	err := downloadFile(ctx, client, filepath.Join(root, "big.bin"), target, nil)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want context.DeadlineExceeded", err)
	}
	if _, statErr := os.Stat(target); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("incomplete local file still exists (stat err = %v)", statErr)
	}
}
