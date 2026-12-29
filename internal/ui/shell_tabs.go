package ui

import (
	"fmt"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"github.com/mRemoteNG/mremoteng-go/internal/profiles"
)

// This file holds how the window opens, closes and restores its session tabs.

// tabSelected keeps an embedded RDP window visible only on its own tab; Fyne
// tabs share one X11 window, so an orphaned child would cover the whole app.
func (s *screen) tabSelected(item *container.TabItem) {
	s.renameKeyTab = item
	focusTerminal := s.terminalFocused()
	if item == s.localTerminalGroup && s.localTerminals != nil {
		item = s.localTerminals.Selected()
	}
	s.applyEmbeddedVisibility(item)
	s.applyTerminalVisibility(item)
	for id := range s.panels {
		if s.openTabs[id] != item {
			continue
		}
		s.highlightTabConnection(id)
		// Clicking a tab header clears widget focus. Leave it there for
		// window shortcuts; programmatic switches from a terminal keep it.
		if focusTerminal {
			for _, panel := range s.tabPanels(id) {
				if panel.term != nil {
					panel.term.focus()
					break
				}
			}
		}
	}
	s.rememberSessions()
}

// highlightTabConnection selects, in the connection tree, the connection a session
// tab belongs to, so the tree always shows which entry the visible tab is. A
// quick-connect tab is not in the tree and changes nothing, and neither does a
// Config panel with unsaved edits: switching tabs must not discard them.
func (s *screen) highlightTabConnection(id string) {
	if s.index == nil || s.selected == id {
		return
	}
	if s.panels[id].profile.Protocol == localTerminalProtocol && !s.isDirty() {
		s.selectLocalTerminal()
		return
	}
	uid := connectionUID(id)
	profile, listed := s.index.profiles[uid]
	if !listed || s.isDirty() {
		return
	}
	s.focusConnection(profile)
	s.populate(profile)
}

// tabReordered persists the new tab order after a drag or keyboard move.
func (s *screen) tabReordered(item *container.TabItem, index int) {
	s.rememberSessions()
	if item == nil {
		return
	}
	s.setStatus(fmt.Sprintf("Moved %q to tab position %d of %d.", item.Text, index+1, len(s.tabs.Items)))
}

func (s *screen) tabClosed(item *container.TabItem) {
	if item == s.localTerminalGroup && s.localTerminals != nil {
		s.closeLocalTerminalGroup()
	} else {
		s.forgetSessionTab(item)
	}
	if len(s.tabs.Items) == 0 {
		s.tabs.Append(s.welcome)
		s.tabs.Select(s.welcome)
	}
	s.rememberSessions()
}

func (s *screen) forgetSessionTab(item *container.TabItem) {
	if s.renameKeyTab == item {
		s.renameKeyTab = s.selectedSessionTab()
	}
	for id, tab := range s.openTabs {
		if tab == item {
			// Closing a session tab ends its session, which removes the embedded
			// window instead of leaving it behind.
			for _, panel := range s.tabPanels(id) {
				panel.disconnectShell()
			}
			delete(s.openTabs, id)
			delete(s.panels, id)
			delete(s.tabTitles, item)
			return
		}
	}
}

func (s *screen) openSessionTab(profile profiles.Profile) {
	if tab, ok := s.openTabs[profile.ID]; ok {
		s.updateTabTitle(tab, profile.Name)
		if panel, known := s.panels[profile.ID]; known {
			panel.profile = profile
			// Rebuild the bar with the new name/endpoint; the slot keeps the live
			// terminal widget, so an open session survives a rename. A tab that
			// was split keeps its layout as it is.
			if panel.pane == nil {
				tab.Content = panel.content()
			} else if root := panel.pane.root(); root.panel != nil {
				root.view.Objects = []fyne.CanvasObject{panel.content()}
				root.view.Refresh()
			}
		}
		s.tabs.Refresh()
		s.tabs.Select(tab)
		s.rememberSessions()
		return
	}
	panel := s.newSessionPanel(profile)
	tab := s.newSessionTabItem(profile.Name, newRootPane(panel).view)
	s.openTabs[profile.ID] = tab
	s.panels[profile.ID] = panel
	s.tabs.Append(tab)
	s.tabs.Select(tab)
	s.rememberSessions()
}

// rememberSessions stores the tabs the window has open, in tab order, and the
// selected one. The write is best effort and its error is dropped on purpose: this
// is window state, and a read-only or full disk must not interrupt the click that
// changed a tab.
func (s *screen) rememberSessions() {
	if s.restoring || !s.ownsWindowState() || s.tabs == nil {
		return
	}
	byTab := make(map[*container.TabItem]string, len(s.openTabs))
	for id, tab := range s.openTabs {
		byTab[tab] = id
	}
	ids := make([]string, 0, len(byTab))
	kept := map[string]bool{}
	for _, item := range s.tabs.Items {
		id, known := byTab[item]
		if !known {
			continue
		}
		// A quick-connect tab has no stored profile, so reopening it would show a tab
		// for a connection that cannot come back. Leave it out.
		if _, stored := s.profileByID(id); !stored {
			continue
		}
		ids = append(ids, id)
		kept[id] = true
	}
	layouts := make(map[string]profiles.PaneLayout, len(ids))
	for _, id := range ids {
		panel := s.panels[id]
		if panel == nil || panel.pane == nil {
			continue
		}
		if layout := layoutOf(panel.pane.root()); layout != nil {
			layouts[id] = *layout
		}
	}
	selected, _ := byTab[s.tabs.Selected()]
	if !kept[selected] {
		selected = ""
	}
	// Nothing to record and nothing recorded: skip the write, so a quick-connect tab
	// or a window with no sessions does not touch the file on every click.
	if selected == s.ws.active && sameSessions(ids, s.ws.sessions) && sameLayouts(layouts, s.ws.layouts) {
		return
	}
	_ = s.ws.setSessions(ids, selected, layouts)
}

// sameSessions reports whether two tab lists are equal and in the same order.
func sameSessions(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

// restoreSessions reopens the tabs the previous run left open, unconnected: no
// credential is stored, so each tab waits with Connect enabled for the user. Tabs
// whose connection no longer exists are dropped, and the pruned list is written
// back so the store stops carrying them.
func (s *screen) restoreSessions() {
	if !s.prefs.reopenTabs() || len(s.ws.sessions) == 0 {
		return
	}
	s.restoring = true
	for _, id := range s.ws.sessions {
		profile, known := s.profileByID(id)
		if !known {
			continue
		}
		s.openSessionTab(profile)
		if layout, divided := s.ws.layouts[id]; divided {
			if panel, open := s.panels[id]; open {
				s.restorePanes(panel, &layout)
			}
		}
	}
	s.restoring = false
	if active, known := s.profileByID(s.ws.active); known {
		if tab, open := s.openTabs[active.ID]; open {
			s.tabs.Select(tab)
		}
	}
	s.rememberSessions()
}

// applyTerminalVisibility draws the terminals of the selected tab only. Every
// terminal keeps consuming its session's output; the hidden ones just skip the
// repaint work until their tab comes back.
func (s *screen) applyTerminalVisibility(selected *container.TabItem) {
	for id := range s.panels {
		hidden := s.openTabs[id] != selected
		for _, panel := range s.tabPanels(id) {
			if panel.term != nil {
				panel.term.setPaused(hidden)
			}
		}
	}
}

// panelShown reports whether the panel is in the selected tab. A panel that no
// tab owns yet counts as shown, so a terminal never starts out frozen.
func (s *screen) panelShown(panel *sessionPanel) bool {
	if s.tabs == nil {
		return true
	}
	for id := range s.panels {
		for _, candidate := range s.tabPanels(id) {
			if candidate == panel {
				return s.openTabs[id] == s.selectedSessionTab()
			}
		}
	}
	return true
}

func (s *screen) selectedSessionTab() *container.TabItem {
	selected := s.tabs.Selected()
	if selected == s.localTerminalGroup && s.localTerminals != nil {
		return s.localTerminals.Selected()
	}
	return selected
}

func (s *screen) requestRenameTab() {
	if s.selectedPanel() == nil {
		s.setStatus("Select a session tab to rename it.")
		return
	}
	s.showRenameTabDialog(s.selectedSessionTab(), "Rename tab")
}

func (s *screen) requestRenameGroup() {
	if s.localTerminalGroup == nil || s.tabs.Selected() != s.localTerminalGroup {
		s.setStatus("Select the Local Terminal group to rename it.")
		return
	}
	s.showRenameTabDialog(s.localTerminalGroup, "Rename group")
}

func (s *screen) showRenameTabDialog(tab *container.TabItem, heading string) {
	entry := widget.NewEntry()
	entry.SetText(tab.Text)
	s.showTextDialog(heading, "Rename", entry, func() {
		s.renameTab(tab, entry.Text)
	})
}

func (s *screen) renameTab(tab *container.TabItem, raw string) {
	title := strings.TrimSpace(raw)
	if title == "" {
		s.setProblem("Enter a name for the tab.")
		return
	}
	s.tabTitles[tab] = title
	s.updateTabTitle(tab, title)
	if s.localTerminals != nil {
		s.localTerminals.Refresh()
	}
	s.tabs.Refresh()
}

func (s *screen) updateTabTitle(tab *container.TabItem, fallback string) {
	if title, custom := s.tabTitles[tab]; custom {
		tab.Text = title
		return
	}
	tab.Text = fallback
}
