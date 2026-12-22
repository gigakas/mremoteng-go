package ui

import (
	"image"
	"path/filepath"
	"testing"
	"time"

	"fyne.io/fyne/v2"

	rdpclient "github.com/mRemoteNG/mremoteng-go/internal/protocol/rdp"
	sshclient "github.com/mRemoteNG/mremoteng-go/internal/protocol/ssh"
	vncclient "github.com/mRemoteNG/mremoteng-go/internal/protocol/vnc"
	"github.com/mRemoteNG/mremoteng-go/internal/vault"
)

func TestConnectShell_TabClosedWhileDialling_ClosesTheLateSession(t *testing.T) {
	s := newTestScreen(t, &fakeStore{})
	release := make(chan struct{})
	shell := &fakeShell{}
	shell.output = shell.gate.reader()
	t.Cleanup(shell.gate.release)
	s.openShell = func(sshclient.Target, sshclient.Options, sshclient.TermSize) (shellSession, sshclient.Result, error) {
		<-release
		return shell, sshclient.Result{}, nil
	}
	panel := s.newSessionPanel(sshPanelProfile(t, "tester"))

	panel.connectShell()
	panel.disconnectShell() // what closing the tab runs
	close(release)

	if !waitFor(t, func() bool { return shell.closed }) {
		t.Fatal("the session that arrived after the close was left open")
	}
	if panel.shell != nil || panel.term != nil {
		t.Error("the closed panel attached the late session")
	}
}

func TestConnectRDP_ClosedWhileLaunching_DestroysTheArea(t *testing.T) {
	s := newTestScreen(t, &fakeStore{})
	area := &fakeArea{id: 7}
	s.embedder = func(fyne.Window, fyne.CanvasObject, fyne.CanvasObject) (embeddedArea, error) { return area, nil }
	release := make(chan struct{})
	session := &fakeRDPSession{done: make(chan struct{})}
	s.launchRDP = func(rdpclient.Target, rdpclient.Options) (rdpSession, error) {
		<-release
		return session, nil
	}
	panel := s.newSessionPanel(sampleProfile(t, "Win", "", "RDP", "win.example.com", 3389))

	panel.connectShell()
	panel.shutdown()
	close(release)

	if !waitFor(t, func() bool { return session.closed && area.destroyed }) {
		t.Fatalf("closed=%v destroyed=%v, want both", session.closed, area.destroyed)
	}
	if panel.rdp != nil || panel.embedded != nil {
		t.Error("the closed panel attached the late session")
	}
}

func TestConnectVNC_EmptyPasswordField_UsesTheVault(t *testing.T) {
	s := newTestScreen(t, &fakeStore{})
	profile := sampleProfile(t, "Desktop", "", "VNC", "vnc.example.com", 5900)
	opened, err := vault.Create(filepath.Join(t.TempDir(), "secrets.json"), "master-password")
	if err != nil {
		t.Fatalf("create vault: %v", err)
	}
	if err := opened.Set(profile.ID, "stored"); err != nil {
		t.Fatalf("set: %v", err)
	}
	s.vault = opened
	passwords := make(chan string, 1)
	s.dialVNC = func(_ string, config vncclient.Config) (vncSession, error) {
		passwords <- config.Password
		return &fakeVNC{pixels: image.NewRGBA(image.Rect(0, 0, 1, 1))}, nil
	}

	s.newSessionPanel(profile).connectVNC()

	select {
	case got := <-passwords:
		if got != "stored" {
			t.Errorf("password = %q, want the vault secret", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("VNC was not dialled")
	}
}

func TestReadOutput_EarlierSessionEnding_KeepsTheCurrentOne(t *testing.T) {
	s := newTestScreen(t, &fakeStore{})
	panel := s.newSessionPanel(sshPanelProfile(t, "tester"))
	first, second := &fakeShell{}, &fakeShell{}
	first.output, second.output = first.gate.reader(), second.gate.reader()
	t.Cleanup(second.gate.release)
	panel.startSession(first, sshclient.Result{})
	panel.disconnectShell()
	panel.startSession(second, sshclient.Result{})

	first.gate.release()
	waitFor(t, func() bool { return panel.shell == nil })

	if panel.shell != second {
		t.Error("the end of an earlier session dropped the current one")
	}
}
