package ui

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	sshclient "github.com/mRemoteNG/mremoteng-go/internal/protocol/ssh"
)

// gatedSource is a file source whose operations can be held open, standing in
// for a slow remote host so a test can tell whether the UI thread waited.
type gatedSource struct {
	localSource

	mu      sync.Mutex
	gate    chan struct{}
	fail    map[string]bool
	removed []string
	mkdirs  []string
	renames [][2]string
	lists   int
}

func (s *gatedSource) block() {
	if s.gate != nil {
		<-s.gate
	}
}

func (s *gatedSource) List(string) ([]fileEntry, error) {
	s.mu.Lock()
	s.lists++
	s.mu.Unlock()
	return nil, nil
}

func (s *gatedSource) Mkdir(dir string) error {
	s.block()
	s.mu.Lock()
	s.mkdirs = append(s.mkdirs, dir)
	s.mu.Unlock()
	return nil
}

func (s *gatedSource) Remove(target string) error {
	s.block()
	s.mu.Lock()
	s.removed = append(s.removed, target)
	failed := s.fail[target]
	s.mu.Unlock()
	if failed {
		return errors.New("permission denied")
	}
	return nil
}

func (s *gatedSource) Rename(from, to string) error {
	s.block()
	s.mu.Lock()
	s.renames = append(s.renames, [2]string{from, to})
	s.mu.Unlock()
	return nil
}

func (s *gatedSource) stats() (lists int, removed, mkdirs []string, renames [][2]string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lists, append([]string(nil), s.removed...), append([]string(nil), s.mkdirs...), append([][2]string(nil), s.renames...)
}

// releaseOnce closes a gate at most once, so a failing assertion still unblocks
// the worker the test parked.
func releaseOnce(gate chan struct{}) func() {
	var once sync.Once
	return func() { once.Do(func() { close(gate) }) }
}

// remoteBrowserForTest builds the minimum browser the file operations need.
func remoteBrowserForTest(t *testing.T, source *gatedSource) (*remoteBrowser, *filePane) {
	t.Helper()
	app := test.NewApp()
	t.Cleanup(app.Quit)
	screen := newTestScreen(t, &fakeStore{})
	screen.confirm = (&fakeConfirm{accept: true}).ask
	pane := newFilePane(source, "Transfer")
	pane.dir = "/remote"
	browser := &remoteBrowser{
		screen: screen,
		status: widget.NewLabel(""),
		local:  newFilePane(localSource{}, "Local"),
		remote: newFilePane(localSource{}, "Remote"),
	}
	return browser, pane
}

func TestRemoteBrowser_DeleteEntries_RunsOffTheUIThread(t *testing.T) {
	gate := make(chan struct{})
	release := releaseOnce(gate)
	defer release()
	browser, pane := remoteBrowserForTest(t, &gatedSource{gate: gate})

	returned := make(chan struct{})
	go func() {
		browser.deleteEntries(pane, []fileEntry{{Name: "a.txt", Path: "/remote/a.txt"}}, "Remote")
		close(returned)
	}()
	select {
	case <-returned:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("deleteEntries waited for the filesystem on the UI thread")
	}

	release()
	if !waitFor(t, func() bool { return strings.Contains(browser.status.Text, "Deleted 1 item(s)") }) {
		t.Fatalf("status = %q, want the delete reported", browser.status.Text)
	}
}

func TestRemoteBrowser_DeleteEntries_PartialFailureStillRefreshes(t *testing.T) {
	source := &gatedSource{fail: map[string]bool{"/remote/a.txt": true}}
	browser, pane := remoteBrowserForTest(t, source)
	entries := []fileEntry{
		{Name: "a.txt", Path: "/remote/a.txt"},
		{Name: "b.txt", Path: "/remote/b.txt"},
	}

	browser.deleteEntries(pane, entries, "Remote")

	if !waitFor(t, func() bool { return strings.Contains(browser.status.Text, "Deleted 1 of 2") }) {
		t.Fatalf("status = %q, want the partial failure reported", browser.status.Text)
	}
	lists, removed, _, _ := source.stats()
	if len(removed) != 2 {
		t.Fatalf("removed = %v, want the queue to continue past the failure", removed)
	}
	if lists == 0 {
		t.Fatal("the pane was not refreshed after the partial failure")
	}
}

func TestRemoteBrowser_CreateNamedFolder_RunsOffTheUIThread(t *testing.T) {
	gate := make(chan struct{})
	release := releaseOnce(gate)
	defer release()
	source := &gatedSource{gate: gate}
	browser, pane := remoteBrowserForTest(t, source)

	returned := make(chan struct{})
	go func() {
		browser.createNamedFolder(pane, "logs", "Remote")
		close(returned)
	}()
	select {
	case <-returned:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("createNamedFolder waited for the filesystem on the UI thread")
	}

	release()
	if !waitFor(t, func() bool { return strings.Contains(browser.status.Text, "folder created") }) {
		t.Fatalf("status = %q, want the creation reported", browser.status.Text)
	}
	_, _, mkdirs, _ := source.stats()
	if len(mkdirs) != 1 || mkdirs[0] != "/remote/logs" {
		t.Fatalf("mkdirs = %v, want /remote/logs", mkdirs)
	}
}

func TestRemoteBrowser_RenameEntryTo_RunsOffTheUIThread(t *testing.T) {
	gate := make(chan struct{})
	release := releaseOnce(gate)
	defer release()
	source := &gatedSource{gate: gate}
	browser, pane := remoteBrowserForTest(t, source)
	entry := fileEntry{Name: "old.txt", Path: "/remote/old.txt"}

	returned := make(chan struct{})
	go func() {
		browser.renameEntryTo(pane, entry, "new.txt", "Remote")
		close(returned)
	}()
	select {
	case <-returned:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("renameEntryTo waited for the filesystem on the UI thread")
	}

	release()
	if !waitFor(t, func() bool { return strings.Contains(browser.status.Text, "Renamed old.txt to new.txt") }) {
		t.Fatalf("status = %q, want the rename reported", browser.status.Text)
	}
	_, _, _, renames := source.stats()
	if len(renames) != 1 || renames[0] != [2]string{"/remote/old.txt", "/remote/new.txt"} {
		t.Fatalf("renames = %v, want old.txt renamed to new.txt", renames)
	}
}

func TestRemoteBrowser_ConfirmOverwrite_ExistingDestination_AsksWithTheName(t *testing.T) {
	app := test.NewApp()
	t.Cleanup(app.Quit)
	screen := newTestScreen(t, &fakeStore{})
	guard := &messageConfirm{accept: false}
	screen.confirm = guard.ask
	browser := &remoteBrowser{screen: screen, status: widget.NewLabel("")}
	destination := newFilePane(localSource{}, "Remote")
	destination.dir = "/remote"
	destination.all = []fileEntry{{Name: "report.txt"}, {Name: "other.txt"}}
	started := false

	browser.confirmOverwrite([]fileEntry{{Name: "report.txt"}, {Name: "new.txt"}}, destination, func() {
		started = true
	})

	if started {
		t.Fatal("the copy started without the overwrite confirmation")
	}
	if len(guard.messages) != 1 || !strings.Contains(guard.messages[0], "report.txt") ||
		!strings.Contains(guard.messages[0], "1 item(s)") {
		t.Fatalf("message = %v, want the conflicting name and its count", guard.messages)
	}
}

func TestRemoteBrowser_ConfirmOverwrite_NewDestination_StartsWithoutAsking(t *testing.T) {
	app := test.NewApp()
	t.Cleanup(app.Quit)
	screen := newTestScreen(t, &fakeStore{})
	guard := &messageConfirm{accept: true}
	screen.confirm = guard.ask
	browser := &remoteBrowser{screen: screen, status: widget.NewLabel("")}
	destination := newFilePane(localSource{}, "Remote")
	destination.all = []fileEntry{{Name: "other.txt"}}
	started := false

	browser.confirmOverwrite([]fileEntry{{Name: "new.txt"}}, destination, func() { started = true })

	if !started {
		t.Fatal("a copy without conflicts must start")
	}
	if len(guard.messages) != 0 {
		t.Fatalf("confirmations = %v, want none", guard.messages)
	}
}

func TestRemoteBrowser_SecondTransfer_IsRefusedWhileOneRuns(t *testing.T) {
	app := test.NewApp()
	t.Cleanup(app.Quit)
	screen := newTestScreen(t, &fakeStore{})
	browser := &remoteBrowser{
		screen: screen,
		status: widget.NewLabel(""),
		local:  newFilePane(localSource{}, "Local"),
		remote: newFilePane(localSource{}, "Remote"),
	}
	release := make(chan struct{})
	started := make(chan struct{}, 2)
	run := func(context.Context, sshclient.TransferProgress) error {
		started <- struct{}{}
		<-release
		return nil
	}

	browser.transfer("Uploading", run)
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("the first transfer never started")
	}
	browser.transfer("Downloading", run)
	select {
	case <-started:
		t.Fatal("a second transfer started while the first was running")
	case <-time.After(100 * time.Millisecond):
	}
	if !strings.Contains(browser.status.Text, "already running") {
		t.Fatalf("status = %q, want the second transfer refused", browser.status.Text)
	}

	close(release)
	if !waitFor(t, func() bool { return !browser.running }) {
		t.Fatal("the browser stayed busy after the first transfer finished")
	}
}
