package ui

import (
	"io"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	sshclient "github.com/mRemoteNG/mremoteng-go/internal/protocol/ssh"
)

// stallLink is a connection whose writes stall until the test lets them through
// or the link is closed, like a socket whose peer stopped reading.
type stallLink struct {
	pass   chan struct{}
	closed chan struct{}
	once   sync.Once

	mu  sync.Mutex
	log []string
}

func newStallLink() *stallLink {
	return &stallLink{pass: make(chan struct{}), closed: make(chan struct{})}
}

func (l *stallLink) record(entry string) error {
	select {
	case <-l.pass:
	case <-l.closed:
		return io.ErrClosedPipe
	}
	l.mu.Lock()
	l.log = append(l.log, entry)
	l.mu.Unlock()
	return nil
}

func (l *stallLink) entries() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.log...)
}

func (l *stallLink) Read([]byte) (int, error) { <-l.closed; return 0, io.EOF }
func (l *stallLink) Write(p []byte) (int, error) {
	return len(p), l.record(string(p))
}
func (l *stallLink) Close() error { l.once.Do(func() { close(l.closed) }); return nil }

type stallShell struct{ *stallLink }

func (s stallShell) Output() io.Reader    { return s.stallLink }
func (s stallShell) Input(p []byte) error { return s.record(string(p)) }
func (s stallShell) Resize(size sshclient.TermSize) error {
	return s.record("resize")
}

// returnsPromptly fails the test if f is still running after a second.
func returnsPromptly(t *testing.T, what string, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		f()
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatalf("%s blocked the calling (UI) goroutine", what)
	}
}

func TestTerminalInput_StalledShell_DoesNotBlockTheUIAndKeepsOrder(t *testing.T) {
	s := newTestScreen(t, &fakeStore{})
	link := newStallLink()
	t.Cleanup(func() { _ = link.Close() })
	panel := s.newSessionPanel(sshPanelProfile(t, "tester"))
	returnsPromptly(t, "installing the terminal", func() {
		panel.startSession(stallShell{link}, sshclient.Result{})
	})

	returnsPromptly(t, "typing and resizing", func() {
		panel.term.TypedRune('a')
		panel.term.onResize(100, 30)
		panel.term.TypedRune('b')
	})
	close(link.pass)

	want := "a|resize|b"
	if !waitFor(t, func() bool { return strings.HasSuffix(strings.Join(link.entries(), "|"), want) }) {
		t.Fatalf("sent %q, want %q", link.entries(), want)
	}
	panel.disconnectShell()
}

func TestTerminalInput_StalledStream_DoesNotBlockTheUI(t *testing.T) {
	s := newTestScreen(t, &fakeStore{})
	link := newStallLink()
	t.Cleanup(func() { _ = link.Close() })
	panel := s.newSessionPanel(sampleProfile(t, "Router", "", "TELNET", "router.example.com", 23))
	before := goroutinesIn("(*inputQueue).run")
	panel.startStream(link, "telnet")

	returnsPromptly(t, "typing", func() { panel.term.TypedRune('a') })
	returnsPromptly(t, "disconnecting", panel.disconnectShell)

	if !waitFor(t, func() bool { return goroutinesIn("(*inputQueue).run") <= before }) {
		t.Fatal("the input writer outlived the session")
	}
}

// goroutinesIn counts the frames of the named function across all goroutines.
// Other tests leave sessions open, so callers compare against an earlier count.
func goroutinesIn(name string) int {
	buffer := make([]byte, 8<<20)
	return strings.Count(string(buffer[:runtime.Stack(buffer, true)]), name+"(")
}

// floodStream produces output as fast as it is read, until it is closed or has
// produced limit bytes.
type floodStream struct {
	limit  int64
	read   atomic.Int64
	closed atomic.Bool
}

func (f *floodStream) Read(p []byte) (int, error) {
	at := f.read.Load()
	if f.closed.Load() || at >= f.limit {
		return 0, io.EOF
	}
	n := int(min(int64(len(p)), f.limit-at))
	for i := range p[:n] {
		p[i] = byte((at + int64(i)) % 251)
	}
	f.read.Add(int64(n))
	return n, nil
}

func (f *floodStream) Write(p []byte) (int, error) { return len(p), nil }
func (f *floodStream) Close() error                { f.closed.Store(true); return nil }

// floodBound is the most a reader may take in while the UI does not run: what
// may be pending plus the read it is holding.
const floodBound = 128 * 1024

func TestReadStream_FloodWhileTheUIIsBusy_BlocksTheReader(t *testing.T) {
	s := newTestScreen(t, &fakeStore{})
	stream := &floodStream{limit: 8 << 20}
	panel := s.newSessionPanel(sampleProfile(t, "Router", "", "TELNET", "router.example.com", 23))
	before := goroutinesIn("ui.pumpBytes")
	panel.startStream(stream, "telnet")

	time.Sleep(200 * time.Millisecond) // no UI turn happens meanwhile
	if got := stream.read.Load(); got > floodBound {
		t.Errorf("read %d bytes with the UI stalled, want at most %d", got, floodBound)
	}

	// Closing the session must release the blocked reader without a UI turn.
	panel.disconnectShell()
	deadline := time.Now().Add(2 * time.Second)
	for goroutinesIn("ui.pumpBytes") > before {
		if time.Now().After(deadline) {
			t.Fatal("the reader stayed blocked after the session closed")
		}
		time.Sleep(time.Millisecond)
	}
	drainUI()
}

func TestPumpBytes_Backpressure_DeliversEverythingInOrder(t *testing.T) {
	const total = 1 << 20
	var got []byte
	closed := false
	done := make(chan struct{})
	go func() {
		defer close(done)
		pumpBytes(&floodStream{limit: total}, nil,
			func(data []byte) { got = append(got, data...) },
			func() { closed = true })
	}()
	if !waitFor(t, func() bool { return closed }) {
		t.Fatalf("pump did not finish, delivered %d bytes", len(got))
	}
	<-done
	if len(got) != total {
		t.Fatalf("delivered %d bytes, want %d", len(got), total)
	}
	for i, value := range got {
		if value != byte(i%251) {
			t.Fatalf("byte %d = %d, out of order", i, value)
		}
	}
}

func TestInputQueue_Full_RejectsWholeWritesUntilThereIsRoom(t *testing.T) {
	link := newStallLink()
	queue := newInputQueue(func(p []byte) { _ = link.record(string(p)) }, nil)
	t.Cleanup(func() { queue.stop(); _ = link.Close() })

	// An empty queue takes a paste of any size.
	if !queue.send(make([]byte, 2*maxQueuedInput)) {
		t.Fatal("a large paste into an idle session was discarded")
	}
	if queue.send([]byte("x")) {
		t.Fatal("input was queued past the bound of a stalled session")
	}
	close(link.pass)
	if !waitFor(t, func() bool { return queue.send([]byte("y")) }) {
		t.Fatal("the queue never took input again")
	}
}
