package ui

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

func TestCycleTabs_NestedTabGroup_TraversesBothDirections(t *testing.T) {
	s := newTestScreen(t, &fakeStore{})
	newTab := func(title string) *container.TabItem { return container.NewTabItem(title, widget.NewLabel(title)) }
	first, second, last := newTab("First terminal"), newTab("Second terminal"), newTab("Last tab")
	s.localTerminals = container.NewDocTabs(first, second)
	s.localTerminalGroup = container.NewTabItem(localTerminalName, s.localTerminals)
	s.tabs.Append(s.localTerminalGroup)
	s.tabs.Append(last)
	actions := viewMenuItem(t, s, "Navigate").ChildMenu.Items
	next, previous := actions[0].Action, actions[1].Action

	for _, step := range []struct {
		move func()
		want *container.TabItem
	}{
		{next, first}, {next, second}, {next, last}, {next, s.welcome},
		{previous, last}, {previous, second}, {previous, first}, {previous, s.welcome},
	} {
		step.move()
		if got := s.selectedSessionTab(); got != step.want {
			t.Fatalf("selected tab = %v, want %q", got, step.want.Text)
		}
	}
}

func TestMovePaneFocus_DirectionalShortcuts_FocusAdjacentTerminals(t *testing.T) {
	s, first := openSplitTestTab(t)
	right, ok := s.addPane(first, true)
	if !ok {
		t.Fatal("could not split right")
	}
	below, ok := s.addPane(right, false)
	if !ok {
		t.Fatal("could not split down")
	}
	for _, panel := range []*sessionPanel{first, right, below} {
		panel.term = newTermWidget(80, 24, nil, nil)
		panel.installTerminal()
	}
	first.pane.root().view.Resize(fyne.NewSize(800, 600))
	canvas := s.win.Canvas()
	canvas.Focus(first.term)

	for _, step := range []struct {
		key  fyne.KeyName
		want *sessionPanel
	}{
		{fyne.KeyRight, right}, {fyne.KeyDown, below}, {fyne.KeyDown, below},
		{fyne.KeyUp, right}, {fyne.KeyLeft, first},
	} {
		s.movePaneFocus(step.key)
		if got := canvas.Focused(); got != step.want.term {
			t.Fatalf("%s focused %p, want %p", step.key, got, step.want.term)
		}
	}
}
