package ui

import (
	"slices"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
)

func (s *screen) navigationMenu() *fyne.MenuItem {
	item := fyne.NewMenuItem("Navigate", nil)
	item.ChildMenu = fyne.NewMenu("Navigate",
		navigationItem("Next tab", fyne.KeyTab, fyne.KeyModifierControl, func() { s.cycleTabs(1) }),
		navigationItem("Previous tab", fyne.KeyTab, fyne.KeyModifierControl|fyne.KeyModifierShift, func() { s.cycleTabs(-1) }),
		navigationItem("Move tab left", fyne.KeyPageUp, fyne.KeyModifierControl|fyne.KeyModifierShift, func() { s.moveSelectedTab(-1) }),
		navigationItem("Move tab right", fyne.KeyPageDown, fyne.KeyModifierControl|fyne.KeyModifierShift, func() { s.moveSelectedTab(1) }),
		fyne.NewMenuItemSeparator(),
		navigationItem("Focus pane left", fyne.KeyLeft, fyne.KeyModifierAlt, func() { s.movePaneFocus(fyne.KeyLeft) }),
		navigationItem("Focus pane right", fyne.KeyRight, fyne.KeyModifierAlt, func() { s.movePaneFocus(fyne.KeyRight) }),
		navigationItem("Focus pane above", fyne.KeyUp, fyne.KeyModifierAlt, func() { s.movePaneFocus(fyne.KeyUp) }),
		navigationItem("Focus pane below", fyne.KeyDown, fyne.KeyModifierAlt, func() { s.movePaneFocus(fyne.KeyDown) }),
	)
	return item
}

func navigationItem(label string, key fyne.KeyName, mods fyne.KeyModifier, action func()) *fyne.MenuItem {
	item := fyne.NewMenuItem(label, action)
	item.Shortcut = &desktop.CustomShortcut{KeyName: key, Modifier: mods}
	return item
}

type tabDestination struct {
	main, nested *container.TabItem
}

func (d tabDestination) item() *container.TabItem {
	if d.nested != nil {
		return d.nested
	}
	return d.main
}

// cycleTabs treats the local group's subtabs as consecutive stops between its
// neighbors. Either direction can enter and leave the group using the same key.
func (s *screen) cycleTabs(step int) {
	if s.modalDepth != 0 {
		return
	}
	var destinations []tabDestination
	for _, tab := range s.tabs.Items {
		if tab == s.localTerminalGroup && len(s.localTerminals.Items) > 0 {
			for _, nested := range s.localTerminals.Items {
				destinations = append(destinations, tabDestination{main: tab, nested: nested})
			}
		} else {
			destinations = append(destinations, tabDestination{main: tab})
		}
	}
	if len(destinations) < 2 {
		return
	}
	current := s.selectedSessionTab()
	if current == nil {
		current = s.tabs.Selected()
	}
	index := slices.IndexFunc(destinations, func(d tabDestination) bool { return d.item() == current })
	if index < 0 {
		return
	}
	target := destinations[(index+step+len(destinations))%len(destinations)]
	s.win.Canvas().Unfocus()
	if target.nested != nil {
		s.localTerminals.Select(target.nested)
	}
	s.tabs.Select(target.main)
	s.focusSessionPanel(s.selectedPanel())
}

// moveSelectedTab reorders the active tab, or the active terminal inside the
// local terminal group, by one slot. Dragging a tab header calls Move directly.
func (s *screen) moveSelectedTab(step int) {
	if s.modalDepth != 0 || step == 0 || s.tabs == nil {
		return
	}
	tabs := s.tabs
	selected := tabs.Selected()
	if selected == s.localTerminalGroup && s.localTerminals != nil {
		tabs = s.localTerminals
		selected = tabs.Selected()
	}
	if selected == nil {
		return
	}
	from := tabs.indexOf(selected)
	target := from + step
	if from < 0 || target < 0 || target >= len(tabs.Items) {
		if step < 0 {
			s.setStatus("The tab is already at the left edge.")
		} else {
			s.setStatus("The tab is already at the right edge.")
		}
		return
	}
	tabs.MoveTab(selected, target)
}

func (s *screen) movePaneFocus(direction fyne.KeyName) {
	if s.modalDepth != 0 {
		return
	}
	active := s.selectedPanel()
	if active == nil || active.pane == nil {
		return
	}
	panels := active.pane.root().leaves()
	focused := s.win.Canvas().Focused()
	if focused != nil {
		active = nil
		for _, panel := range panels {
			if focused == panel.term || focused == panel.connect || focused == panel.password {
				active = panel
				break
			}
		}
		if active == nil {
			return
		}
	}
	driver := s.app.Driver()
	bounds := rectOf(driver, active.pane.view)
	var neighbor *sessionPanel
	var bestGap, bestOverlap float32
	for _, panel := range panels {
		if panel == active {
			continue
		}
		gap, overlap := paneDistance(bounds, rectOf(driver, panel.pane.view), direction)
		if gap >= 0 && overlap > 0 && (neighbor == nil || gap < bestGap || gap == bestGap && overlap > bestOverlap) {
			neighbor, bestGap, bestOverlap = panel, gap, overlap
		}
	}
	s.focusSessionPanel(neighbor)
}

// paneDistance compares edges along the direction of travel and measures the
// overlap across that direction. A negative gap means the pane lies elsewhere.
func paneDistance(from, to rect, direction fyne.KeyName) (gap, overlap float32) {
	if direction == fyne.KeyUp || direction == fyne.KeyDown {
		from = rect{x: from.y, y: from.x, width: from.height, height: from.width}
		to = rect{x: to.y, y: to.x, width: to.height, height: to.width}
	}
	gap = to.x - (from.x + from.width)
	if direction == fyne.KeyLeft || direction == fyne.KeyUp {
		gap = from.x - (to.x + to.width)
	}
	return gap, minF(from.y+from.height, to.y+to.height) - maxF(from.y, to.y)
}

func (s *screen) focusSessionPanel(panel *sessionPanel) {
	if panel == nil {
		return
	}
	canvas := s.win.Canvas()
	switch {
	case panel.term != nil:
		canvas.Focus(panel.term)
	case panel.vncView != nil:
		canvas.Focus(panel.vncView)
	case !panel.connect.Disabled():
		canvas.Focus(panel.connect)
	}
}
