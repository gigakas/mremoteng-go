package ui

import (
	"fmt"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
)

// tabPalette holds the marker colours given to session tabs. Fyne's DocTabs draw
// every tab button with the same background, so each tab carries a coloured dot
// as its icon instead; the colours are mid-tone so they read on light and dark
// themes alike.
var tabPalette = []string{
	"#1E88E5", // blue
	"#43A047", // green
	"#FB8C00", // orange
	"#8E24AA", // purple
	"#E53935", // red
	"#00ACC1", // cyan
	"#FDD835", // yellow
	"#D81B60", // pink
	"#6D4C41", // brown
	"#7CB342", // lime
}

// tabColorIcons are built once, so a tab's icon can be matched back to its
// palette slot by identity.
var tabColorIcons = func() []fyne.Resource {
	icons := make([]fyne.Resource, len(tabPalette))
	for i, colour := range tabPalette {
		svg := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">`+
			`<circle cx="12" cy="12" r="8" fill="%s"/></svg>`, colour)
		icons[i] = fyne.NewStaticResource(fmt.Sprintf("tab-colour-%d.svg", i), []byte(svg))
	}
	return icons
}()

// nextTabColor returns the marker for a new tab: the first palette colour no
// open tab uses, or, once every colour is taken, the least used one, so tabs
// opened side by side never share a colour while the palette lasts.
func nextTabColor(items []*container.TabItem) fyne.Resource {
	uses := make([]int, len(tabColorIcons))
	for _, item := range items {
		for i, icon := range tabColorIcons {
			if item.Icon == icon {
				uses[i]++
			}
		}
	}
	best := 0
	for i := range uses {
		if uses[i] < uses[best] {
			best = i
		}
	}
	return tabColorIcons[best]
}

// newSessionTabItem builds a session tab with its own colour marker.
func (s *screen) newSessionTabItem(name string, content fyne.CanvasObject) *container.TabItem {
	return container.NewTabItemWithIcon(name, nextTabColor(s.tabs.Items), content)
}
