package ssh

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTrace_EnvUnset_WritesNothing(t *testing.T) {
	t.Setenv(traceEnv, "")
	if trace.enabled() {
		t.Fatal("tracing must be off without the environment variable")
	}
	trace.printf("ignored") // must not panic or create anything
}

func TestTrace_EnvSet_AppendsTimestampedLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "trace.log")
	t.Setenv(traceEnv, path)
	trace.printf("event %s", "hello")
	trace.printf("event %s", "again")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read trace: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], "event hello") || !strings.Contains(lines[1], "event again") {
		t.Fatalf("trace = %q, want two event lines", data)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf("trace file mode = %v, want 0600", info.Mode().Perm())
	}
}

func TestTracedConn_CountsBytesAndLogsSamples(t *testing.T) {
	path := filepath.Join(t.TempDir(), "trace.log")
	t.Setenv(traceEnv, path)
	client, server := net.Pipe()
	traced := &tracedConn{Conn: client, done: make(chan struct{})}
	go traced.sample(20 * time.Millisecond)
	go func() {
		buf := make([]byte, 64)
		_, _ = server.Read(buf)
		_, _ = server.Write([]byte("pong"))
	}()
	if _, err := traced.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	reply := make([]byte, 4)
	if _, err := traced.Read(reply); err != nil {
		t.Fatal(err)
	}
	time.Sleep(80 * time.Millisecond)
	_ = traced.Close()
	_ = server.Close()
	time.Sleep(50 * time.Millisecond)

	if traced.out.Load() != 4 || traced.in.Load() != 4 {
		t.Fatalf("counted out=%d in=%d, want 4 and 4", traced.out.Load(), traced.in.Load())
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "writes=1") || !strings.Contains(string(data), "closed") {
		t.Fatalf("trace = %q, want a sample with the write and the close event", data)
	}
}
