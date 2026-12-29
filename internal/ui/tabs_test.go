package ui

import (
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

func newLabelTab(title string) *container.TabItem {
	return container.NewTabItem(title, widget.NewLabel(title))
}

func tabTitles(items []*container.TabItem) []string {
	titles := make([]string, len(items))
	for i, item := range items {
		titles[i] = item.Text
	}
	return titles
}

func TestReorderTabs_Move_ReordersAndKeepsSelection(t *testing.T) {
	a, b, c := newLabelTab("A"), newLabelTab("B"), newLabelTab("C")
	tabs := newReorderTabs(a, b, c)
	tabs.Select(b)
	var moved *container.TabItem
	var movedIndex int
	tabs.OnReordered = func(item *container.TabItem, index int) {
		moved, movedIndex = item, index
	}

	if !tabs.MoveTab(c, 0) {
		t.Fatal("Move returned false for a real reorder")
	}
	if got := strings.Join(tabTitles(tabs.Items), ""); got != "CAB" {
		t.Fatalf("order = %q, want CAB", got)
	}
	if tabs.Selected() != b {
		t.Error("reordering changed the selected tab")
	}
	if moved != c || movedIndex != 0 {
		t.Errorf("OnReordered = (%v, %d), want (C, 0)", moved, movedIndex)
	}
	if tabs.MoveTab(c, 0) {
		t.Error("Move reported a change for the same slot")
	}
}

func TestReorderTabs_RemoveSelected_SelectsNeighbour(t *testing.T) {
	a, b := newLabelTab("A"), newLabelTab("B")
	tabs := newReorderTabs(a, b)
	var selected *container.TabItem
	tabs.OnSelected = func(item *container.TabItem) { selected = item }
	tabs.Remove(a)
	if tabs.Selected() != b || selected != b {
		t.Fatalf("selected = %v, notified %v, want B", tabs.Selected(), selected)
	}
	if len(tabs.Items) != 1 || tabs.Items[0] != b {
		t.Fatalf("items = %v, want only B", tabs.Items)
	}
}

func TestTabDropIndex_CountsTabsBeforeThePointer(t *testing.T) {
	centers := []float32{40, 130, 220}
	for _, tc := range []struct {
		name    string
		dragged int
		x       float32
		want    int
	}{
		{"first stays", 0, 20, 0},
		{"first past second", 0, 135, 1},
		{"first past last", 0, 300, 2},
		{"last to front", 2, 20, 0},
		{"last to middle", 2, 50, 1},
		{"middle stays", 1, 100, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tabDropIndex(centers, tc.dragged, tc.x); got != tc.want {
				t.Errorf("tabDropIndex(%v, %d, %v) = %d, want %d", centers, tc.dragged, tc.x, got, tc.want)
			}
		})
	}
}

// TestTabChip_ImplementsDraggable guards Fyne's drag contract: DragEnd must
// have the no-argument signature or the driver never starts tab drags.
func TestTabChip_ImplementsDraggable(t *testing.T) {
	tabs := newReorderTabs(newLabelTab("A"))
	var _ fyne.Draggable = (*tabChip)(nil)
	chip := newTabChip(tabs, tabs.Items[0])
	if chip == nil {
		t.Fatal("newTabChip returned nil")
	}
}

func TestTabChip_DragPastNeighbour_MovesTab(t *testing.T) {
	app := test.NewApp()
	t.Cleanup(app.Quit)
	a, b, c := newLabelTab("A"), newLabelTab("B"), newLabelTab("C")
	tabs := newReorderTabs(a, b, c)
	window := test.NewWindow(tabs)
	t.Cleanup(window.Close)
	window.Resize(fyne.NewSize(600, 300))

	driver := app.Driver()
	chipC := tabs.chips[c]
	if chipC == nil {
		t.Fatal("the bar did not create chips for every tab")
	}
	bounds := rectOf(driver, chipC)
	if bounds.width == 0 {
		t.Fatal("the test window did not lay out the tab chips")
	}
	chipA := tabs.chips[a]
	chipA.Dragged(&fyne.DragEvent{
		PointEvent: fyne.PointEvent{
			Position:         fyne.NewPos(10, 10),
			AbsolutePosition: fyne.NewPos(bounds.x+bounds.width+5, bounds.y+bounds.height/2),
		},
		Dragged: fyne.NewDelta(bounds.width, 0),
	})
	chipA.DragEnd()

	if got := strings.Join(tabTitles(tabs.Items), ""); got != "BCA" {
		t.Fatalf("order after dragging A past C = %q, want BCA", got)
	}
	if tabs.Selected() != a {
		t.Error("the dragged tab was not selected")
	}
}

func TestMoveSelectedTab_ReordersAndPersistsTabs(t *testing.T) {
	store, saved := storeWithProfiles(t, "First", "Second")
	s := newTestScreen(t, store)
	s.openSessionTab(saved[0])
	s.openSessionTab(saved[1])
	s.tabs.Select(s.openTabs[saved[0].ID])

	s.moveSelectedTab(1)

	if got := tabIDs(s); len(got) != 2 || got[0] != saved[1].ID || got[1] != saved[0].ID {
		t.Fatalf("screen tabs = %v, want Second then First", got)
	}
	if s.tabs.Selected() != s.openTabs[saved[0].ID] {
		t.Error("moving the tab changed the selection")
	}
	if len(store.openTabs) != 2 || store.openTabs[0] != saved[1].ID || store.openTabs[1] != saved[0].ID {
		t.Fatalf("stored tabs = %v, want the moved order", store.openTabs)
	}
	if s.tabs.Selected() != s.openTabs[saved[0].ID] {
		t.Error("the selected tab is not the moved one")
	}

	s.moveSelectedTab(-1)
	if got := tabIDs(s); len(got) != 2 || got[0] != saved[0].ID || got[1] != saved[1].ID {
		t.Fatalf("screen tabs after moving back = %v, want First then Second", got)
	}

	s.moveSelectedTab(-1) // past the Welcome tab to the first slot
	s.moveSelectedTab(-1)
	if !strings.Contains(s.status.Text, "left edge") {
		t.Errorf("status = %q, want the left-edge notice", s.status.Text)
	}
}

func TestNavigationMenu_OffersTabMoves(t *testing.T) {
	s := newTestScreen(t, &fakeStore{})
	actions := viewMenuItem(t, s, "Navigate").ChildMenu.Items
	labels := make(map[string]*fyne.MenuItem, len(actions))
	for _, item := range actions {
		labels[item.Label] = item
	}
	for _, tc := range []struct {
		label string
		key   fyne.KeyName
	}{
		{"Move tab left", fyne.KeyPageUp},
		{"Move tab right", fyne.KeyPageDown},
	} {
		item := labels[tc.label]
		if item == nil || item.Shortcut == nil {
			t.Fatalf("%s is missing or has no shortcut", tc.label)
		}
		shortcut, ok := item.Shortcut.(*desktop.CustomShortcut)
		if !ok {
			t.Fatalf("%s shortcut = %T, want *desktop.CustomShortcut", tc.label, item.Shortcut)
		}
		if shortcut.KeyName != tc.key || shortcut.Modifier != fyne.KeyModifierControl|fyne.KeyModifierShift {
			t.Errorf("%s shortcut = %v+%v, want Ctrl+Shift+%v", tc.label, shortcut.Modifier, shortcut.KeyName, tc.key)
		}
	}
}
