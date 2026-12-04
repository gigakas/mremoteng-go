package ui

import (
	"testing"

	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

func TestQuickConnectDialog_EnterSubmits(t *testing.T) {
	s := newTestScreen(t, &fakeStore{})
	s.requestQuickConnect()

	focused := s.win.Canvas().Focused()
	entry, ok := focused.(*widget.Entry)
	if !ok || entry == nil {
		t.Fatal("quick connect dialog did not focus a text entry")
	}
	if entry.OnSubmitted == nil {
		t.Fatal("quick connect host entry has no submit handler")
	}

	test.Type(entry, "example.com")
	entry.OnSubmitted(entry.Text)

	if len(s.tabs.Items) != 2 { // welcome + quick tab
		t.Fatalf("tabs = %d, want 2 (welcome + quick connect tab)", len(s.tabs.Items))
	}
}
