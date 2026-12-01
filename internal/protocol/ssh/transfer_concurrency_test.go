package ssh

import (
	"bytes"
	"context"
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
