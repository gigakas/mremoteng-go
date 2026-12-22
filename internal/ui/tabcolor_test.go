package ui

import (
	"testing"

	"fyne.io/fyne/v2/widget"
)

func TestScreen_OpenSessionTabs_GetDistinctColours(t *testing.T) {
	store, saved := storeWithProfiles(t, "First", "Second", "Third")
	s := newTestScreen(t, store)

	seen := map[string]bool{}
	for _, profile := range saved {
		s.openSessionTab(profile)
		icon := s.openTabs[profile.ID].Icon
		if icon == nil {
			t.Fatalf("tab %q has no colour marker", profile.Name)
		}
		if seen[icon.Name()] {
			t.Errorf("tab %q reuses colour %s", profile.Name, icon.Name())
		}
		seen[icon.Name()] = true
	}
}

func TestNextTabColor_ClosedTabColour_IsReused(t *testing.T) {
	store, saved := storeWithProfiles(t, "First", "Second")
	s := newTestScreen(t, store)
	s.openSessionTab(saved[0])
	s.openSessionTab(saved[1])
	freed := s.openTabs[saved[0].ID].Icon

	s.closeSessionTab(saved[0].ID)

	if got := nextTabColor(s.tabs.Items); got != freed {
		t.Errorf("next colour = %s, want the freed %s", got.Name(), freed.Name())
	}
}

func TestNextTabColor_PaletteExhausted_PicksLeastUsed(t *testing.T) {
	store, _ := storeWithProfiles(t, "A")
	s := newTestScreen(t, store)
	for range tabPalette {
		s.tabs.Append(s.newSessionTabItem("x", widget.NewLabel("x")))
	}

	if got := nextTabColor(s.tabs.Items); got != tabColorIcons[0] {
		t.Errorf("next colour = %s, want the first slot once all are used equally", got.Name())
	}
}
