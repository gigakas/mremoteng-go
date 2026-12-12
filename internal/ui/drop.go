package ui

import (
	"fyne.io/fyne/v2"

	"github.com/mRemoteNG/mremoteng-go/internal/profiles"
)

// folderAt returns the folder uid containing point, or "" for none.
func folderAt(point fyne.Position, rects map[string]rect) string {
	for uid, bounds := range rects {
		if isFolderUID(uid) && pointInRect(point, bounds) {
			return uid
		}
	}
	return ""
}

// rowAt returns the uid of any row containing point, folder or connection.
func rowAt(point fyne.Position, rects map[string]rect) string {
	for uid, bounds := range rects {
		if pointInRect(point, bounds) {
			return uid
		}
	}
	return ""
}

// pointInRect reports whether point falls inside bounds, edges included.
func pointInRect(point fyne.Position, bounds rect) bool {
	return point.X >= bounds.x && point.X <= bounds.x+bounds.width &&
		point.Y >= bounds.y && point.Y <= bounds.y+bounds.height
}

// rowRects snapshots where the registered rows are, so a drop can be resolved
// against what is on screen. A pooled row may still be registered under its
// previous uid for a frame, so only the row's current uid counts.
func (s *screen) rowRects() map[string]rect {
	driver := fyne.CurrentApp().Driver()
	rects := make(map[string]rect, len(s.rows))
	for uid, row := range s.rows {
		if row == nil || row.uid != uid {
			continue
		}
		rects[uid] = rectOf(driver, row)
	}
	return rects
}

// dropConnection finishes a drag: the connection moves into the folder under the
// pointer. Dropping on a connection moves it into that connection's folder, so a
// sibling row is never mistaken for empty space, and dropping outside every row
// returns it to the root.
func (s *screen) dropConnection(uid string, point fyne.Position) {
	profile, known := s.index.profiles[uid]
	if !known {
		return
	}
	folder, move := s.dropFolder(profile, rowAt(point, s.rowRects()))
	if !move || folder == profile.Folder {
		return
	}
	s.moveConnection(profile, folder)
}

// dropFolder resolves the folder a connection lands in when it is dropped on
// target, where "" is empty space. A drop on the connection itself is not a move.
func (s *screen) dropFolder(profile profiles.Profile, target string) (string, bool) {
	switch {
	case target == "":
		return "", true
	case target == connectionUID(profile.ID):
		return "", false
	case isFolderUID(target):
		return s.index.folderPath(target), true
	default:
		other, known := s.index.profiles[target]
		if !known {
			return "", false
		}
		return other.Folder, true
	}
}
