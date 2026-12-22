package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"github.com/mRemoteNG/mremoteng-go/internal/profiles"
	sshclient "github.com/mRemoteNG/mremoteng-go/internal/protocol/ssh"
	"image"
	"io"
	"sync"
	"testing"
)

type fakeStore struct {
	profiles  []profiles.Profile
	folders   []string
	defaults  []profiles.FolderDefault
	collapsed []string
	openTabs  []string
	activeTab string
	layouts   map[string]profiles.PaneLayout
	order     []string
	loadErr   error
	saveErr   error
	saves     int
}

type fakeConfirm struct {
	asked    []string
	accept   bool
	declines int
}

// newTestScreenWithPreferences builds a screen after the test has set the
// preferences it needs, which is what the startup path reads before anything else.
func newTestScreenWithPreferences(t *testing.T, store Store, tweak func(fyne.Preferences)) *screen {
	t.Helper()
	app := test.NewApp()
	t.Cleanup(app.Quit)
	if tweak != nil {
		tweak(app.Preferences())
	}
	return newScreen(app, store)
}

func newTestScreen(t *testing.T, store Store) *screen {
	t.Helper()
	app := test.NewApp()
	t.Cleanup(app.Quit)
	return newScreen(app, store)
}

func sampleProfile(t *testing.T, name, folder, protocol, host string, port int) profiles.Profile {
	t.Helper()
	id, err := profiles.NewID()
	if err != nil {
		t.Fatalf("NewID: %v", err)
	}
	return profiles.Profile{ID: id, Name: name, Folder: folder, Protocol: profiles.Protocol(protocol), Host: host, Port: port}
}

func fillConfig(s *screen, name, folder, host, port string) {
	s.props.name.SetText(name)
	s.props.folder.SetText(folder)
	s.props.host.SetText(host)
	s.props.port.SetText(port)
}

func sshPanelProfile(t *testing.T, username string) profiles.Profile {
	t.Helper()
	profile := sampleProfile(t, "Lab server", "", "SSH", "lab.example.com", 22)
	profile.Username = username
	return profile
}

type fakeShell struct {
	input  []byte
	output io.Reader
	closed bool
	sizes  []sshclient.TermSize
	gate   closeGate
}

type fakeVNC struct {
	pixels  *image.RGBA
	pointer [][3]int
	keys    [][2]uint32
	closed  bool
	err     error
}

type fakeStream struct {
	written []byte
	closed  bool
	gate    closeGate
}

// closeGate makes a fake's read side block until the fake is closed, then
// report EOF. The zero value is ready to use.
type closeGate struct {
	once sync.Once
	done chan struct{}
}

func (g *closeGate) init() { g.once.Do(func() { g.done = make(chan struct{}) }) }

func (g *closeGate) release() {
	g.init()
	select {
	case <-g.done:
	default:
		close(g.done)
	}
}

func (g *closeGate) reader() io.Reader {
	g.init()
	return gateReader{g.done}
}

type gateReader struct{ done chan struct{} }

func (r gateReader) Read([]byte) (int, error) {
	<-r.done
	return 0, io.EOF
}

// flushInput waits until the panel's writer has sent everything queued, which
// also makes what the fake session recorded safe to read.
func flushInput(t *testing.T, panel *sessionPanel) {
	t.Helper()
	q := panel.input
	sent := func() bool {
		q.mu.Lock()
		defer q.mu.Unlock()
		return len(q.ops) == 0 && q.size == 0
	}
	if !waitFor(t, sent) {
		t.Fatal("the queued input was not written")
	}
}

type fakeClipboard struct{ content string }

type fakeRDPSession struct {
	closed bool
	done   chan struct{}
	output string
}

type fakeArea struct {
	id        uint64
	destroyed bool
	visible   bool
	// sent records the chords typed into the session, newest last.
	sent [][]uint32
	fail error
}

func (f *fakeArea) SendKeys(keysyms []uint32) error {
	if f.fail != nil {
		return f.fail
	}
	f.sent = append(f.sent, append([]uint32(nil), keysyms...))
	return nil
}

// copyLayouts clones a layout map, so a test store and the window never share one.
func copyLayouts(layouts map[string]profiles.PaneLayout) map[string]profiles.PaneLayout {
	if layouts == nil {
		return nil
	}
	cloned := make(map[string]profiles.PaneLayout, len(layouts))
	for id, layout := range layouts {
		cloned[id] = layout
	}
	return cloned
}
