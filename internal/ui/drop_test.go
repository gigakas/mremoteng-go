package ui

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"

	"github.com/mRemoteNG/mremoteng-go/internal/profiles"
)

// placeRows lays rows out top to bottom in a window of their own, so the driver
// reports absolute positions a drop can be resolved against.
func placeRows(t *testing.T, rows ...*treeRow) {
	t.Helper()
	box := container.NewWithoutLayout()
	for _, row := range rows {
		box.Add(row)
	}
	window := test.NewWindow(box)
	t.Cleanup(window.Close)
	window.Resize(fyne.NewSize(240, 160))
	y := float32(0)
	for _, row := range rows {
		row.Resize(fyne.NewSize(220, 24))
		row.Move(fyne.NewPos(0, y))
		y += 24
	}
	// Only the rows in this window participate in its coordinate space.
	screen := rows[0].screen
	screen.rows = make(map[string]*treeRow, len(rows))
	for _, row := range rows {
		row.register(row.uid)
	}
}

// storedFolderOf returns the folder the store holds for a connection name.
func storedFolderOf(t *testing.T, store *fakeStore, name string) string {
	t.Helper()
	for _, profile := range store.profiles {
		if profile.Name == name {
			return profile.Folder
		}
	}
	t.Fatalf("connection %q is not in the store", name)
	return ""
}

// dropFixture builds a screen with one folder and two connections in it, and
// the rows in the order the tree draws them: folder, then its connections.
func dropFixture(t *testing.T) (*screen, *fakeStore, profiles.Profile, *treeRow, *treeRow, *treeRow) {
	t.Helper()
	first := sampleProfile(t, "one", "Ops", "SSH", "one.example.com", 22)
	second := sampleProfile(t, "two", "Ops", "SSH", "two.example.com", 22)
	store := &fakeStore{
		profiles: []profiles.Profile{first, second},
		folders:  []string{"Ops"},
	}
	s := newTestScreen(t, store)
	folderRow := newTreeRow(s)
	folderRow.setFolder(folderUID("Ops"), "Ops")
	firstRow := newTreeRow(s)
	firstRow.setConnection(connectionUID(first.ID), first)
	secondRow := newTreeRow(s)
	secondRow.setConnection(connectionUID(second.ID), second)
	placeRows(t, folderRow, firstRow, secondRow)
	return s, store, first, folderRow, firstRow, secondRow
}

func TestDropConnection_SiblingConnectionRow_KeepsTheFolder(t *testing.T) {
	s, store, first, _, _, _ := dropFixture(t)

	// The second connection row sits at y 52-76; its folder is Ops.
	s.dropConnection(connectionUID(first.ID), fyne.NewPos(20, 60))

	if folder := storedFolderOf(t, store, "one"); folder != "Ops" {
		t.Fatalf("folder = %q, want Ops: a drop on a sibling must not move the connection to the root", folder)
	}
}

func TestDropConnection_OutsideEveryRow_ReturnsToTheRoot(t *testing.T) {
	s, store, first, _, _, _ := dropFixture(t)

	s.dropConnection(connectionUID(first.ID), fyne.NewPos(20, 400))

	if folder := storedFolderOf(t, store, "one"); folder != "" {
		t.Fatalf("folder = %q, want the root, as the linux-preview plan describes", folder)
	}
}

func TestDropConnection_FolderRow_MovesTheConnectionIntoIt(t *testing.T) {
	root := sampleProfile(t, "loose", "", "SSH", "loose.example.com", 22)
	store := &fakeStore{profiles: []profiles.Profile{root}, folders: []string{"Ops"}}
	s := newTestScreen(t, store)
	folderRow := newTreeRow(s)
	folderRow.setFolder(folderUID("Ops"), "Ops")
	rootRow := newTreeRow(s)
	rootRow.setConnection(connectionUID(root.ID), root)
	placeRows(t, folderRow, rootRow)

	s.dropConnection(connectionUID(root.ID), fyne.NewPos(20, 16))

	if folder := storedFolderOf(t, store, "loose"); folder != "Ops" {
		t.Fatalf("folder = %q, want Ops after dropping on the folder row", folder)
	}
}

func TestTreeRow_DragEnd_TinyMovement_DoesNotMoveTheConnection(t *testing.T) {
	s, store, first, _, _, _ := dropFixture(t)
	row := newTreeRow(s)
	row.setConnection(connectionUID(first.ID), first)

	row.Dragged(&fyne.DragEvent{
		PointEvent: fyne.PointEvent{Position: fyne.NewPos(1, 1), AbsolutePosition: fyne.NewPos(20, 60)},
		Dragged:    fyne.NewDelta(2, 1),
	})
	row.DragEnd()

	if folder := storedFolderOf(t, store, "one"); folder != "Ops" {
		t.Fatalf("folder = %q, want Ops: a drag under the threshold is an accidental click", folder)
	}
}

func TestTreeRow_DragEnd_OntoAFolderRow_MovesTheConnection(t *testing.T) {
	root := sampleProfile(t, "loose", "", "SSH", "loose.example.com", 22)
	store := &fakeStore{profiles: []profiles.Profile{root}, folders: []string{"Ops"}}
	s := newTestScreen(t, store)
	folderRow := newTreeRow(s)
	folderRow.setFolder(folderUID("Ops"), "Ops")
	rootRow := newTreeRow(s)
	rootRow.setConnection(connectionUID(root.ID), root)
	placeRows(t, folderRow, rootRow)

	rootRow.Dragged(&fyne.DragEvent{
		PointEvent: fyne.PointEvent{Position: fyne.NewPos(20, 36), AbsolutePosition: fyne.NewPos(20, 16)},
		Dragged:    fyne.NewDelta(0, -20),
	})
	rootRow.DragEnd()

	if folder := storedFolderOf(t, store, "loose"); folder != "Ops" {
		t.Fatalf("folder = %q, want Ops after the drag ended on the folder row", folder)
	}
}

func TestTreeRow_RecycledForAnotherFolder_ForgetsThePreviousRegistration(t *testing.T) {
	s := newTestScreen(t, &fakeStore{})
	row := newTreeRow(s)
	row.setFolder(folderUID("First"), "First")

	// Fyne pools row objects and hands the same one to a different node.
	row.setFolder(folderUID("Second"), "Second")

	if s.rows[folderUID("First")] == row {
		t.Fatal("the row stayed registered under the folder it no longer shows")
	}
	if s.rows[folderUID("Second")] != row {
		t.Fatal("the row is not registered under the folder it shows")
	}
}

func TestTreeRow_ImplementsDraggable(t *testing.T) {
	// Fyne only starts a drag when DragEnd has the interface's no-argument
	// signature; the wrong one made drag and drop silently unavailable.
	var _ fyne.Draggable = (*treeRow)(nil)
}
