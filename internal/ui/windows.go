package ui

import (
	"slices"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/desktop"

	"github.com/mRemoteNG/mremoteng-go/internal/vault"
)

// windowGroup keeps one workspace and credential state for every main window.
// The first open window owns the single saved session layout.
type windowGroup struct {
	ws      *workspace
	screens []*screen
	loadErr error
	version uint64
	credentials
}

type credentials struct {
	vault     *vault.Vault
	vaultPath string
}

func (s *screen) newWindowItem() *fyne.MenuItem {
	item := fyne.NewMenuItem("New Window", s.openNewWindow)
	item.Shortcut = &desktop.CustomShortcut{KeyName: fyne.KeyN, Modifier: fyne.KeyModifierControl | fyne.KeyModifierShift}
	return item
}

func (s *screen) openNewWindow() {
	if s.modalDepth != 0 {
		return
	}
	window := newWorkspaceScreen(s.app, s.windows)
	window.win.CenterOnScreen()
	window.win.Show()
	SetWindowClass(window.win)
	window.bindFullScreenKeys()
	window.win.RequestFocus()
}

func (s *screen) ownsWindowState() bool {
	return len(s.windows.screens) != 0 && s.windows.screens[0] == s
}

func (s *screen) windowClosed() {
	if s.releaseFullScreenKeys != nil {
		s.releaseFullScreenKeys()
	}
	s.shutdownSessions()
	group := s.windows
	owner := s.ownsWindowState()
	group.screens = slices.DeleteFunc(group.screens, func(window *screen) bool { return window == s })
	if owner && len(group.screens) > 0 {
		group.screens[0].rememberSessions()
	}
}

func (s *screen) requestQuit() {
	if len(s.windows.screens) <= 1 {
		s.closeRequested()
		return
	}
	closeAll := func() {
		// Close the layout owner last so quitting preserves its session layout.
		for i := len(s.windows.screens) - 1; i >= 0; i-- {
			s.windows.screens[i].closeWindow()
		}
	}
	for _, window := range s.windows.screens {
		if window.isDirty() {
			s.confirm("Discard changes and quit?", "Some windows have unsaved connection changes. Discard them and quit?", closeAll, nil)
			return
		}
	}
	closeAll()
}

// connectionsChanged refreshes the source and broadcasts committed changes.
// A peer's unsaved editor stays open; a save against an outdated profile is
// rejected separately, so a stale form cannot overwrite another window's edit.
func (s *screen) connectionsChanged(removed ...string) {
	s.refreshTree()
	s.shareConnections(removed...)
}

func (s *screen) shareConnections(removed ...string) {
	s.windows.version++
	for _, window := range s.windows.screens {
		if window != s {
			window.refreshSharedConnections(removed)
		}
	}
}

func (s *screen) refreshSharedConnections(removed []string) {
	s.setWritable(s.ws.writable)
	for _, id := range removed {
		if _, stillStored := s.profileByID(id); !stillStored {
			s.closeSessionTab(id)
		}
	}
	if !s.isDirty() {
		if profile, exists := s.profileByID(s.selected); exists {
			s.populate(profile)
		} else {
			s.refreshInheritance()
		}
	}
	s.refreshTree()
}

// confirmCurrentWorkspace invalidates a proposed edit if another window changes
// the saved connections while its dialog is open.
func (s *screen) confirmCurrentWorkspace(action func()) func() {
	version := s.windows.version
	return func() {
		if version != s.windows.version {
			s.setWarning("Connections changed while this dialog was open. Reopen it and try again.")
			return
		}
		action()
	}
}
