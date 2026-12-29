package ui

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/widget"

	sshclient "github.com/mRemoteNG/mremoteng-go/internal/protocol/ssh"
)

func TestOpenLocalShell_InteractivePTY_ReceivesInputAndResize(t *testing.T) {
	t.Setenv("SHELL", "")
	t.Setenv("HOME", t.TempDir())
	session, err := openLocalShell(sshclient.TermSize{Cols: 80, Rows: 24}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := session.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := session.Resize(sshclient.TermSize{Cols: 96, Rows: 34}); err != nil {
		t.Fatal(err)
	}
	if err := session.Input([]byte("test -t 0 && printf '\\nPTY dimensions: %s\\n' \"$(stty size)\"\n")); err != nil {
		t.Fatal(err)
	}
	if err := session.(*localShell).master.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	scanner := bufio.NewScanner(session.Output())
	var output []string
	for scanner.Scan() {
		if strings.TrimSpace(scanner.Text()) == "PTY dimensions: 34 96" {
			return
		}
		output = append(output, scanner.Text())
	}
	t.Fatalf("the shell did not report the resized PTY: %v; output: %q", scanner.Err(), output)
}

func TestSplitPane_LocalShell_StartsInTheSourcePaneDirectory(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, "project with spaces")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	s := newTestScreen(t, &fakeStore{})
	t.Cleanup(s.shutdownSessions)
	s.openLocalTerminal()
	parent := s.selectedPanel()
	if !waitFor(t, func() bool { return parent.shell != nil }) {
		t.Fatal("the parent shell did not start")
	}
	if err := parent.shell.Input([]byte("cd './project with spaces'\n")); err != nil {
		t.Fatal(err)
	}
	source := parent.shell.(*localShell)
	if !waitFor(t, func() bool {
		cwd, err := source.workingDirectory()
		return err == nil && cwd == dir
	}) {
		t.Fatal("the parent shell did not change directory")
	}
	s.splitPane(parent, true)
	child := parent.pane.parent.b.panel
	if !waitFor(t, func() bool { return child.shell != nil }) {
		t.Fatal("the child shell did not start")
	}
	cwd, err := child.shell.(*localShell).workingDirectory()
	if err != nil || cwd != dir {
		t.Fatalf("child working directory = %q, err = %v; want %q", cwd, err, dir)
	}
}

func TestOpenLocalTerminal_RepeatedActivation_GroupsIndependentShells(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	t.Setenv("HOME", t.TempDir())
	store := &fakeStore{}
	s := newTestScreen(t, store)
	t.Cleanup(s.shutdownSessions)
	if children := s.tree.ChildUIDs(""); len(children) != 1 || children[0] != localTerminalUID || s.localTerminals != nil {
		t.Fatal("startup should show the built-in row without starting a terminal")
	}
	s.rowActivated(localTerminalUID)
	group := s.localTerminalGroup
	first := s.selectedPanel()
	s.rowActivated(localTerminalUID)
	second := s.selectedPanel()
	if s.tabs.Selected() != group || len(s.tabs.Items) != 2 || len(s.localTerminals.Items) != 2 || first == nil || second == nil || first == second {
		t.Fatal("two activations should open distinct terminals in one group")
	}
	if !waitFor(t, func() bool { return first.shell != nil && second.shell != nil }) {
		t.Fatal("both terminal sessions did not start")
	}
	firstTab, secondTab := s.localTerminals.Items[0], s.localTerminals.Items[1]
	s.tabs.Select(s.welcome)
	s.win.Canvas().Unfocus()
	s.tabs.Select(group)
	renameSelectedWithF2(t, s, "Local Terminal", "Local work")
	s.localTerminals.Select(firstTab)
	renameSelectedWithF2(t, s, "Terminal 1", " Build ")
	if firstTab.Text != "Build" || secondTab.Text != "Terminal 2" || group.Text != "Local work" {
		t.Fatal("renaming should affect only the targeted tab or group")
	}
	s.localTerminals.Select(firstTab)
	if s.selectedPanel() != first || first.term.paused || !second.term.paused {
		t.Fatal("selecting a subtab should activate only its terminal")
	}
	first.term.focus()
	s.win.Canvas().OnTypedKey()(&fyne.KeyEvent{Name: fyne.KeyF2})
	if s.win.Canvas().Focused() != first.term {
		t.Fatal("F2 should leave a focused terminal alone")
	}
	s.localTerminals.Remove(firstTab)
	s.localTerminals.OnClosed(firstTab)
	if first.shell != nil || second.shell == nil || s.selectedPanel() != second {
		t.Fatal("closing a subtab should end only its shell")
	}
	s.tabs.Remove(group)
	s.tabs.OnClosed(group)
	if second.shell != nil || s.localTerminals != nil || store.saves != 0 {
		t.Fatal("closing the group should end remaining shells without saving them")
	}
}

func renameSelectedWithF2(t *testing.T, s *screen, oldTitle, newTitle string) {
	t.Helper()
	canvas := s.win.Canvas()
	canvas.OnTypedKey()(&fyne.KeyEvent{Name: fyne.KeyF2})
	entry, ok := canvas.Focused().(*widget.Entry)
	if !ok || entry.Text != oldTitle {
		t.Fatalf("F2 did not open the rename dialog for %q", oldTitle)
	}
	entry.SetText(newTitle)
	entry.OnSubmitted(entry.Text)
	canvas.Unfocus()
}
