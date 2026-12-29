package ui

import (
	"errors"
	"strings"
	"testing"

	"fyne.io/fyne/v2"

	"github.com/mRemoteNG/mremoteng-go/internal/profiles"
)

func TestNewWindow_FileMenu_UsesTheWorkspaceAndKeepsSeparateTabs(t *testing.T) {
	firstProfile := sampleProfile(t, "First", "", "SSH", "first.example.com", 22)
	secondProfile := sampleProfile(t, "Second", "", "SSH", "second.example.com", 22)
	store := &fakeStore{profiles: []profiles.Profile{firstProfile, secondProfile}}
	first := newTestScreen(t, store)
	first.openConnection(firstProfile)
	store.loadErr = errors.New("opening another window must not reload the store")

	item := first.win.MainMenu().Items[0].Items[0]
	shortcut, ok := item.Shortcut.(fyne.KeyboardShortcut)
	if item.Label != "New Window" || !ok || shortcut.Key() != fyne.KeyN ||
		shortcut.Mod() != fyne.KeyModifierControl|fyne.KeyModifierShift {
		t.Fatal("File > New Window should advertise Ctrl+Shift+N")
	}
	item.Action()
	if len(first.windows.screens) != 2 {
		t.Fatal("New Window did not open a second workspace window")
	}
	second := first.windows.screens[1]
	if second.ws != first.ws || second.credentials != first.credentials ||
		second.index.connections != 2 || len(second.openTabs) != 0 {
		t.Fatal("the second window should share saved connections and credentials but start with no session tabs")
	}
	second.openConnection(secondProfile)
	if !sameSessions(store.openTabs, []string{firstProfile.ID}) || len(first.openTabs) != 1 {
		t.Fatal("the second window changed the first window's session layout")
	}
	first.closeWindow()
	if !second.ownsWindowState() || len(second.windows.screens) != 1 || !sameSessions(store.openTabs, []string{secondProfile.ID}) {
		t.Fatal("closing the first window should leave the second open and able to save its tabs")
	}
}

func TestSave_SharedWorkspace_RejectsAnOutdatedForm(t *testing.T) {
	profile := sampleProfile(t, "Server", "", "SSH", "server.example.com", 22)
	store := &fakeStore{profiles: []profiles.Profile{profile}}
	first := newTestScreen(t, store)
	first.openNewWindow()
	second := first.windows.screens[1]
	second.openConnection(profile)
	second.props.name.SetText("Unsaved edit")
	first.renameConnection(profile, "Saved in first window")

	if got := second.index.label(connectionUID(profile.ID)); got != "Saved in first window" {
		t.Fatalf("the second window lists %q instead of the committed name", got)
	}
	if second.props.name.Text != "Unsaved edit" || second.openTabs[profile.ID].Text != "Saved in first window" {
		t.Fatal("the tab should update while the unsaved form is preserved")
	}
	second.save()
	if !strings.Contains(second.status.Text, "another window") || store.profiles[0].Name != "Saved in first window" {
		t.Fatal("an outdated form overwrote the committed connection")
	}
	second.revert()
	second.props.name.SetText("Saved in second window")
	second.save()
	if first.index.label(connectionUID(profile.ID)) != "Saved in second window" {
		t.Fatal("the second window's save did not appear in the first window")
	}
	first.deleteProfile(store.profiles[0])
	if second.index.connections != 0 || second.openTabs[profile.ID] != nil {
		t.Fatal("the other window kept the removed connection or its session tab")
	}
}
