package ui

import (
	"fmt"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"

	"github.com/mRemoteNG/mremoteng-go/internal/profiles"
)

// withinFolder reports whether path is folder or lives below it.
func withinFolder(path, folder string) bool {
	if folder == "" {
		return path == ""
	}
	return path == folder || strings.HasPrefix(path, folder+"/")
}

// replaceFolderPrefix rewrites path when it is inside old.
func replaceFolderPrefix(path, old, new string) string {
	if new == "" {
		return strings.TrimPrefix(strings.TrimPrefix(path, old), "/")
	}
	return new + strings.TrimPrefix(path, old)
}

// folderSelection returns the selected folder path, if a folder is selected.
func (s *screen) folderSelection() (string, bool) {
	if s.selectedUID == "" || !isFolderUID(s.selectedUID) {
		return "", false
	}
	return s.index.folderPath(s.selectedUID), true
}

// requestNewSubfolder creates a folder inside parent.
func (s *screen) requestNewSubfolder(parent string) {
	entry := widget.NewEntry()
	entry.SetText(parent + "/")
	s.showTextDialog("New folder", "Create", entry, func() { s.addFolder(entry.Text) })
}

// requestRenameFolder asks for the new path of the selected folder.
func (s *screen) requestRenameFolder() {
	current, ok := s.folderSelection()
	if !ok {
		s.setStatus("Select a folder in the tree to rename it.")
		return
	}
	entry := widget.NewEntry()
	entry.SetText(current)
	s.showTextDialog("Rename folder", "Rename", entry, s.confirmCurrentWorkspace(func() { s.renameFolder(current, entry.Text) }))
}

// textDialogWidth keeps these dialogs compact: the standard Fyne form dialog
// grows with its content and can overflow, while a fixed width never scrolls.
const (
	textDialogWidth  = 440
	textDialogHeight = 130
)

// showTextDialog asks for a single line of text in a fixed-size popup.
func (s *screen) showTextDialog(title, confirm string, entry *widget.Entry, onConfirm func()) {
	var popup *modal
	submit := func() {
		popup.Hide()
		onConfirm()
	}
	entry.OnSubmitted = func(string) { submit() }
	confirmBtn := widget.NewButton(confirm, submit)
	confirmBtn.Importance = widget.HighImportance
	cancelBtn := widget.NewButton("Cancel", func() { popup.Hide() })
	content := container.NewVBox(
		widget.NewLabel(title),
		entry,
		container.NewHBox(layout.NewSpacer(), cancelBtn, confirmBtn),
	)
	popup = s.showModal(content, fyne.NewSize(textDialogWidth, textDialogHeight))
	s.win.Canvas().Focus(entry)
}

// requestFolderDefaults edits the values a folder shares with its descendants.
func (s *screen) requestFolderDefaults(path string) {
	username := widget.NewEntry()
	port := widget.NewEntry()
	for _, item := range s.ws.defaults {
		if item.Path == path {
			username.SetText(item.Username)
			if item.Port != 0 {
				port.SetText(strconv.Itoa(item.Port))
			}
		}
	}
	username.SetPlaceHolder("Shared username")
	port.SetPlaceHolder("Shared port")
	var popup *modal
	save := s.confirmCurrentWorkspace(func() { s.saveFolderDefaults(path, username.Text, port.Text) })
	saveBtn := widget.NewButton("Save", func() {
		popup.Hide()
		save()
	})
	saveBtn.Importance = widget.HighImportance
	content := container.NewVBox(
		widget.NewLabelWithStyle("Folder defaults: "+path, fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		username,
		port,
		container.NewHBox(layout.NewSpacer(), widget.NewButton("Cancel", func() { popup.Hide() }), saveBtn),
	)
	popup = s.showModal(content, fyne.NewSize(textDialogWidth, 190))
}

// saveFolderDefaults persists the shared values for one folder.
func (s *screen) saveFolderDefaults(path, username, portText string) {
	if !s.requireWritable("Editing folder defaults") {
		return
	}
	port := 0
	if portText != "" {
		parsed, err := strconv.Atoi(strings.TrimSpace(portText))
		if err != nil {
			s.setProblem("Folder default port must be a number.")
			return
		}
		port = parsed
	}
	if err := s.ws.setFolderDefaults(path, strings.TrimSpace(username), port); err != nil {
		s.setProblem("Could not save the folder defaults: " + err.Error())
		return
	}
	if s.selected != "" {
		if profile, known := s.profileByID(s.selected); known {
			s.populate(profile)
		}
	}
	s.shareConnections()
	s.setStatus("Folder defaults saved for " + path + ".")
}

// renameFolder moves folder (and everything below it) to a new path.
func (s *screen) renameFolder(old, raw string) {
	if !s.requireWritable("Renaming folders") {
		return
	}
	folder := strings.Trim(strings.TrimSpace(raw), "/")
	segments, err := profiles.FolderSegments(folder)
	if err != nil || len(segments) == 0 {
		s.setProblem("Cannot rename folder: use names like Production or Production/Web.")
		return
	}
	if folder == old {
		return
	}
	if withinFolder(folder, old) {
		s.setProblem("Cannot rename " + old + " into itself.")
		return
	}
	for _, existing := range s.ws.folders {
		if existing == folder || strings.HasPrefix(existing, folder+"/") && !withinFolder(existing, old) {
			s.setProblem("Cannot rename folder: " + folder + " already exists.")
			return
		}
	}

	if err := s.ws.renameFolder(old, folder); err != nil {
		s.setProblem("Could not rename folder: " + err.Error())
		return
	}
	if s.selected != "" {
		if profile, known := s.profileByID(s.selected); known {
			s.baseline = profile
		}
	}
	s.connectionsChanged()
	s.selectUID(folderUID(folder))
	s.setStatus("Folder renamed to " + folder + ".")
}

// requestDeleteFolder confirms removing the selected folder.
func (s *screen) requestDeleteFolder() {
	current, ok := s.folderSelection()
	if !ok {
		s.setStatus("Select a folder in the tree to delete it.")
		return
	}
	affected := 0
	for _, profile := range s.ws.profiles {
		if withinFolder(profile.Folder, current) {
			affected++
		}
	}
	message := fmt.Sprintf("Delete folder %q?", current)
	if affected > 0 {
		message = fmt.Sprintf("Delete folder %q and its %d connection(s)? This cannot be undone.", current, affected)
	}
	s.confirm("Delete folder", message, s.confirmCurrentWorkspace(func() { s.deleteFolder(current) }), nil)
}

func (s *screen) deleteFolder(folder string) {
	if !s.requireWritable("Deleting folders") {
		return
	}
	removed := s.ws.connectionsWithin(folder)
	if err := s.ws.deleteFolder(folder); err != nil {
		s.setProblem("Could not delete folder: " + err.Error())
		return
	}
	for _, id := range removed {
		s.closeSessionTab(id)
	}
	s.forgetSecrets(removed...)
	s.resetEditor()
	s.connectionsChanged(removed...)
	s.setStatus("Folder " + folder + " deleted.")
}

// requestRenameConnection edits the connection name with the same mouse-first
// dialog used for folders.
func (s *screen) requestRenameConnection() {
	profile, known := s.profileByID(s.selected)
	if !known {
		s.setStatus("Select a connection in the tree to rename it.")
		return
	}
	entry := widget.NewEntry()
	entry.SetText(profile.Name)
	s.showTextDialog("Rename connection", "Rename", entry, s.confirmCurrentWorkspace(func() {
		s.renameConnection(profile, entry.Text)
	}))
}

// renameConnection applies a new connection name and refreshes tree and tab.
func (s *screen) renameConnection(profile profiles.Profile, raw string) {
	if !s.requireWritable("Renaming connections") {
		return
	}
	updated := profile
	updated.Name = strings.TrimSpace(raw)
	if err := updated.Validate(); err != nil {
		s.setProblem("Cannot rename connection: " + err.Error())
		return
	}
	if err := s.ws.renameProfile(updated); err != nil {
		s.setProblem("Could not rename connection: " + err.Error())
		return
	}
	if tab, open := s.openTabs[profile.ID]; open {
		s.updateTabTitle(tab, updated.Name)
		s.tabs.Refresh()
	}
	if s.selected == profile.ID {
		s.populate(updated)
	}
	s.connectionsChanged()
	s.selectUID(connectionUID(profile.ID))
	s.setStatus("Renamed connection to " + updated.Name + ".")
}

// moveConnection places profile in folder; an empty path moves it to the root.
func (s *screen) moveConnection(profile profiles.Profile, raw string) {
	if !s.requireWritable("Moving connections") {
		return
	}
	folder := strings.Trim(strings.TrimSpace(raw), "/")
	if folder != "" {
		if segments, err := profiles.FolderSegments(folder); err != nil || len(segments) == 0 {
			s.setProblem("Cannot move the connection: use names like Production or Production/Web.")
			return
		}
	}
	updated, exists := s.profileByID(profile.ID)
	if !exists {
		s.setProblem("The connection was removed before it could be moved.")
		return
	}
	updated.Folder = folder
	if err := s.ws.putConnection(updated); err != nil {
		s.setProblem("Could not move the connection: " + err.Error())
		return
	}
	if s.selected == profile.ID {
		s.populate(updated)
	}
	s.connectionsChanged()
	s.selectUID(connectionUID(profile.ID))
	if folder == "" {
		s.setStatus("Moved " + profile.Name + " to the root.")
		return
	}
	s.setStatus("Moved " + profile.Name + " to " + folder + ".")
}

// closeSessionTab closes and forgets the tab of a removed connection.
func (s *screen) closeSessionTab(id string) {
	if tab, open := s.openTabs[id]; open {
		for _, panel := range s.tabPanels(id) {
			panel.shutdown()
		}
		delete(s.openTabs, id)
		delete(s.panels, id)
		delete(s.tabTitles, tab)
		s.tabs.Remove(tab)
		if len(s.tabs.Items) == 0 {
			s.tabs.Append(s.welcome)
			s.tabs.Select(s.welcome)
		}
	}
	if s.selected == id && !s.isDirty() {
		s.resetEditor()
	}
	s.rememberSessions()
}
