package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// This file holds the window-level keyboard shortcuts that act on the focused
// terminal.

// toggleLog shows or hides the activity console with its own status-bar icon.
// registerControlShortcuts registers Ctrl+<key> so Fyne delivers the combination
// to the focused terminal instead of dropping it: key events carry no modifier
// information, and only a few control combinations are built in.
func (s *screen) registerControlShortcuts() {
	canvas := s.win.Canvas()
	if canvas == nil {
		return
	}
	canvas.SetOnTypedKey(s.handleWindowKey)
	canvas.AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyF3, Modifier: fyne.KeyModifierControl | fyne.KeyModifierShift},
		func(fyne.Shortcut) { s.toggleFullScreenSidebar() })
	for key := range controlCodes {
		if handledByFyne[key] {
			continue
		}
		key := key
		canvas.AddShortcut(&desktop.CustomShortcut{KeyName: key, Modifier: fyne.KeyModifierControl},
			func(fyne.Shortcut) { s.sendControlToFocused(key) })
	}
	// Shift-Tab is the one shifted key a terminal tells apart from its plain form, and it
	// cannot arrive as a typed key: key events carry no modifier state, so Tab alone is
	// completion. A registered chord is the only way to see the shift.
	canvas.AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyTab, Modifier: fyne.KeyModifierShift},
		func(fyne.Shortcut) { s.sendKeySequenceToFocused("\x1b[Z") })
	// Zoom is keys only: Fyne scroll events carry no modifiers, and reading the
	// Ctrl state from X misreported it on Wayland/XWayland, so a plain wheel
	// zoomed instead of scrolling and froze the console.
	canvas.AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyEqual, Modifier: fyne.KeyModifierControl},
		func(fyne.Shortcut) { s.zoomFocusedTerminal(2) })
	canvas.AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyMinus, Modifier: fyne.KeyModifierControl},
		func(fyne.Shortcut) { s.zoomFocusedTerminal(-2) })
	canvas.AddShortcut(&desktop.CustomShortcut{KeyName: fyne.Key0, Modifier: fyne.KeyModifierControl},
		func(fyne.Shortcut) { s.resetFocusedTerminalZoom() })
	canvas.AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyF, Modifier: fyne.KeyModifierControl},
		func(fyne.Shortcut) {
			if s.filter != nil && !s.sidebarCollapsed {
				s.win.Canvas().Focus(s.filter)
			}
		})
	canvas.AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyN, Modifier: fyne.KeyModifierControl},
		func(fyne.Shortcut) {
			if !s.terminalFocused() {
				s.requestNew()
			}
		})
	canvas.AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyS, Modifier: fyne.KeyModifierControl},
		func(fyne.Shortcut) {
			if !s.terminalFocused() {
				s.save()
			}
		})
	canvas.AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyDelete}, func(fyne.Shortcut) { s.deleteTreeSelection() })
	canvas.AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyReturn}, func(fyne.Shortcut) { s.handleEnter() })
	canvas.AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyEnter}, func(fyne.Shortcut) { s.handleEnter() })
}

// Plain F2 goes through the canvas only when a widget has not taken keyboard
// focus. In particular, a focused session still receives its own function keys.
func (s *screen) handleWindowKey(event *fyne.KeyEvent) {
	if event.Name != fyne.KeyF2 || s.modalDepth != 0 || s.win.Canvas().Focused() != nil {
		return
	}
	tab := s.renameKeyTab
	if tab != nil && tab == s.localTerminalGroup && tab == s.tabs.Selected() {
		s.requestRenameGroup()
		return
	}
	if tab != nil && tab == s.selectedSessionTab() && s.selectedPanel() != nil {
		s.requestRenameTab()
	}
}

// sendKeySequenceToFocused writes raw bytes to the focused terminal. It is how keys the
// terminal has to synthesise (the shift-tab sequence) reach the shell.
func (s *screen) sendKeySequenceToFocused(sequence string) {
	term, ok := s.focusedTerminal()
	if !ok || sequence == "" {
		return
	}
	term.sendBytes([]byte(sequence))
}

// zoomFocusedTerminal changes the font size of the focused terminal.
func (s *screen) zoomFocusedTerminal(delta float32) {
	if term, ok := s.focusedTerminal(); ok {
		term.adjustZoom(delta)
	}
}

// resetFocusedTerminalZoom returns the focused terminal to the default size.
func (s *screen) resetFocusedTerminalZoom() {
	if term, ok := s.focusedTerminal(); ok {
		term.adjustZoom(theme.TextSize() - term.textSize())
	}
}

// focusedTerminal returns the terminal that owns the keyboard.
func (s *screen) focusedTerminal() (*termWidget, bool) {
	canvas := s.win.Canvas()
	if canvas == nil {
		return nil, false
	}
	term, ok := canvas.Focused().(*termWidget)
	return term, ok
}

// sendControlToFocused delivers a control byte to the focused terminal, if any.
func (s *screen) sendControlToFocused(key fyne.KeyName) {
	canvas := s.win.Canvas()
	if canvas == nil {
		return
	}
	term, ok := canvas.Focused().(*termWidget)
	if !ok {
		return
	}
	if code, known := controlCodes[key]; known {
		term.sendBytes([]byte{code})
	}
}

// terminalFocused reports whether a terminal widget owns the keyboard, so global
// shortcuts do not steal keys from an active session.
func (s *screen) terminalFocused() bool {
	_, ok := s.focusedTerminal()
	return ok
}

// deleteTreeSelection deletes the selected tree row when the tree has keyboard
// focus.
func (s *screen) deleteTreeSelection() {
	canvas := s.win.Canvas()
	if canvas == nil || canvas.Focused() != s.tree {
		return
	}
	uid := s.selectedUID
	if uid == "" {
		return
	}
	if isFolderUID(uid) {
		s.withDiscardGuard(func() {
			s.focusFolder(uid)
			s.requestDeleteFolder()
		})
		return
	}
	profile, known := s.index.profiles[uid]
	if !known {
		return
	}
	s.withDiscardGuard(func() {
		s.focusConnection(profile)
		s.requestDelete()
	})
}

// handleEnter activates the selected tree row when the tree has focus, or connects
// the selected session when no text input owns the keyboard. The session password
// field is the one text input where Enter means "connect".
func (s *screen) handleEnter() {
	canvas := s.win.Canvas()
	if canvas == nil {
		return
	}
	focused := canvas.Focused()
	if focused == s.tree {
		s.activateTreeSelection()
		return
	}
	if s.terminalFocused() {
		return
	}
	panel := s.selectedPanel()
	if entry, ok := focused.(*widget.Entry); ok {
		if panel == nil || entry != panel.password {
			return
		}
	}
	if panel == nil || panel.connect == nil || panel.connect.Disabled() {
		return
	}
	panel.connectShell()
}

// activateTreeSelection opens the selected connection or folder when the tree has
// keyboard focus, so Enter acts like activating the row.
func (s *screen) activateTreeSelection() {
	canvas := s.win.Canvas()
	if canvas == nil || canvas.Focused() != s.tree {
		return
	}
	uid := s.selectedUID
	if uid == "" {
		return
	}
	s.rowActivated(uid)
}
