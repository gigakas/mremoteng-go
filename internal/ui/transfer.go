package ui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/widget"

	"github.com/mRemoteNG/mremoteng-go/internal/transfer"
)

// requestImport opens a file picker for an mRemoteNG XML or CSV file.
func (s *screen) requestImport() {
	picker := dialog.NewFileOpen(func(reader fyne.URIReadCloser, err error) {
		if err != nil || reader == nil {
			return
		}
		defer func() {
			if closeErr := reader.Close(); closeErr != nil {
				s.setProblem("Could not close the imported file: " + closeErr.Error())
			}
		}()
		data, readErr := os.ReadFile(reader.URI().Path())
		if readErr != nil {
			s.setProblem("Could not read the file: " + readErr.Error())
			return
		}
		s.importBytes(reader.URI().Path(), data, "")
	}, s.win)
	picker.SetFilter(storage.NewExtensionFileFilter([]string{".xml", ".csv"}))
	// Fyne's chooser draws into the canvas, so an embedded session window would cover
	// it exactly like one of our own dialogs.
	picker.SetOnClosed(s.modalGuard())
	picker.Show()
}

// importBytes parses a file and shows the preview. A protected XML file asks for
// its password first.
func (s *screen) importBytes(path string, data []byte, password string) {
	preview, err := importPreview(path, data, password)
	if errors.Is(err, transfer.ErrNeedPassword) {
		s.showSecretDialog("Password for "+filepath.Base(path), "Decrypt", func(secret string) {
			s.importBytes(path, data, secret)
		})
		return
	}
	if err != nil {
		s.setProblem("Import failed: " + err.Error())
		return
	}
	s.showImportPreview(path, preview)
}

// importPreview detects the format and parses it.
func importPreview(path string, data []byte, password string) (transfer.Preview, error) {
	extension := strings.ToLower(filepath.Ext(path))
	if extension == ".xml" || (extension != ".csv" && strings.Contains(string(data), "<Connections")) {
		return transfer.ReadXML(data, password)
	}
	return transfer.ReadCSV(data)
}

// showImportPreview asks how to apply the import.
func (s *screen) showImportPreview(path string, preview transfer.Preview) {
	summary := importSummary(preview, s.duplicateCount(preview))
	content := container.NewVBox(
		widget.NewLabelWithStyle(filepath.Base(path)+" ("+string(preview.Format)+")", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		widget.NewLabel(summary),
	)
	var popup *modal
	hide := func() { popup.Hide() }
	merge, replace := s.importActions(preview, hide)
	buttons := container.NewHBox(layout.NewSpacer(), widget.NewButton("Cancel", hide))
	if replace != nil {
		buttons.Add(replace)
	}
	buttons.Add(merge)
	content.Add(buttons)
	popup = s.showModal(content, fyne.NewSize(520, 190))
}

// importActions builds the buttons a preview offers. Replace deletes every
// current connection, so it is withheld when the file would leave nothing in
// their place.
func (s *screen) importActions(preview transfer.Preview, hide func()) (merge, replace *widget.Button) {
	merge = widget.NewButton("Merge", func() {
		hide()
		s.applyImport(preview, false)
	})
	merge.Importance = widget.HighImportance
	if len(preview.Profiles) == 0 {
		return merge, nil
	}
	replace = widget.NewButton("Replace", func() {
		hide()
		s.confirmReplaceImport(preview)
	})
	replace.Importance = widget.DangerImportance
	return merge, replace
}

// confirmReplaceImport asks before the import deletes the current connections.
// The prompt names both counts, because replacing is the only import mode that
// removes data.
func (s *screen) confirmReplaceImport(preview transfer.Preview) {
	message := fmt.Sprintf("Replace all %d existing connection(s) with the %d from this file? "+
		"Removed connections and folders cannot be restored.", len(s.ws.profiles), len(preview.Profiles))
	s.confirm("Replace all connections?", message, s.confirmCurrentWorkspace(func() { s.applyImport(preview, true) }), nil)
}

// importSummary describes what the import would do.
func importSummary(preview transfer.Preview, duplicates int) string {
	var builder strings.Builder
	fmt.Fprintf(&builder, "%d connection(s) and %d folder(s) found.", len(preview.Profiles), len(preview.Folders))
	if duplicates > 0 {
		fmt.Fprintf(&builder, " %d already exist and will be skipped when merging.", duplicates)
	}
	if preview.Unsupported > 0 {
		fmt.Fprintf(&builder, " %d row(s) skipped: unsupported protocol or invalid values.", preview.Unsupported)
	}
	if preview.Dropped > 0 {
		fmt.Fprintf(&builder, " %d password(s) were dropped: saved passwords are never imported.", preview.Dropped)
	}
	if preview.Encrypted {
		builder.WriteString(" The file was protected.")
	}
	return builder.String()
}

// duplicateCount reports how many imported profiles already exist by name and
// folder, which is what merging skips.
func (s *screen) duplicateCount(preview transfer.Preview) int {
	existing := map[string]bool{}
	for _, profile := range s.ws.profiles {
		existing[strings.ToLower(profile.Name)+"\x00"+profile.Folder] = true
	}
	count := 0
	for _, profile := range preview.Profiles {
		if existing[strings.ToLower(profile.Name)+"\x00"+profile.Folder] {
			count++
		}
	}
	return count
}

// applyImport merges or replaces the store with the imported connections.
func (s *screen) applyImport(preview transfer.Preview, replace bool) {
	if replace && len(preview.Profiles) == 0 {
		s.setProblem("Import replace refused: the file contains no connections to replace the existing ones.")
		return
	}
	if !s.requireWritable("Importing") {
		return
	}
	var removed []string
	if replace {
		removed = s.ws.connectionIDs()
	}
	added, skipped, err := s.ws.importInto(preview.Profiles, preview.Folders, replace)
	if err != nil {
		s.setProblem("Could not save the imported connections: " + err.Error())
		return
	}
	s.forgetSecrets(removed...)
	for _, id := range removed {
		if _, stillStored := s.profileByID(id); !stillStored {
			s.closeSessionTab(id)
		}
	}
	s.connectionsChanged(removed...)
	s.tree.OpenAllBranches()
	mode := "merged"
	if replace {
		mode = "replaced"
	}
	s.setStatus(fmt.Sprintf("Import %s: %d connection(s) added, %d skipped.", mode, added, skipped))
}

// unionFolders appends folders that are not present yet, parents first.
func unionFolders(existing []string, incoming []string) []string {
	known := map[string]bool{}
	for _, folder := range existing {
		known[folder] = true
	}
	result := append([]string(nil), existing...)
	for _, folder := range incoming {
		if !known[folder] {
			known[folder] = true
			result = append(result, folder)
		}
	}
	return result
}

// requestExportXML writes the current connections as XML.
func (s *screen) requestExportXML() {
	s.requestExport(".xml", true)
}

// requestExportCSV writes the current connections as CSV.
func (s *screen) requestExportCSV() {
	s.requestExport(".csv", false)
}

// requestExport asks for a folder and a file name and, for XML, an optional
// password. Fyne's save dialog is deliberately not used: it opens the chosen
// target with truncation before its callback runs, so a cancelled password
// prompt or a failed build left an existing export at zero bytes.
func (s *screen) requestExport(extension string, secret bool) {
	if !s.requireWritable("Exporting") {
		return
	}
	picker := dialog.NewFolderOpen(func(dir fyne.ListableURI, err error) {
		if err != nil || dir == nil {
			return
		}
		s.askExportName(dir.Path(), extension, secret)
	}, s.win)
	picker.SetOnClosed(s.modalGuard())
	picker.Show()
}

// askExportName asks for the file name and, for XML, the password. Nothing is
// written until the document has been built in memory.
func (s *screen) askExportName(dir, extension string, secret bool) {
	entry := widget.NewEntry()
	entry.SetText("mremoteng-connections" + extension)
	s.showTextDialog("Export connections", "Export", entry, func() {
		path, err := exportPath(dir, entry.Text, extension)
		if err != nil {
			s.setProblem("Export failed: " + err.Error())
			return
		}
		if secret {
			s.showSecretDialog("Password for the export (optional)", "Export", func(password string) {
				s.finishExport(path, extension, password)
			})
			return
		}
		s.finishExport(path, extension, "")
	})
}

// finishExport builds the document and then writes it, so a build failure never
// touches the destination.
func (s *screen) finishExport(path, extension, password string) {
	err := exportConnections(path, func() ([]byte, error) {
		return s.buildExport(extension, password)
	})
	if err != nil {
		s.setProblem("Export failed: " + err.Error())
		return
	}
	s.setStatus("Exported " + fmt.Sprintf("%d connection(s) to %s.", len(s.ws.profiles), filepath.Base(path)))
}

// buildExport renders the connections in the requested format.
func (s *screen) buildExport(extension, password string) ([]byte, error) {
	if extension == ".csv" {
		return transfer.WriteCSV(s.ws.profiles, s.ws.folders, s.ws.defaults...)
	}
	return transfer.WriteXML(s.ws.profiles, s.ws.folders, password, s.ws.defaults...)
}

// exportPath joins a folder and a typed file name, adding the extension when it
// is missing. The folder picker already chose the directory, so a name with a
// path separator is refused rather than silently escaping it.
func exportPath(dir, raw, extension string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
		return "", errors.New("the file name cannot be empty or contain a path separator")
	}
	if !strings.HasSuffix(strings.ToLower(name), extension) {
		name += extension
	}
	return filepath.Join(dir, name), nil
}

// exportConnections builds the export first and then writes it atomically: an
// existing file is replaced only once the new bytes are complete, so a cancel
// or a failure never leaves a truncated export behind.
func exportConnections(path string, build func() ([]byte, error)) error {
	data, err := build()
	if err != nil {
		return err
	}
	return writeFileAtomic(path, data, 0o600)
}

// writeFileAtomic writes data to a temporary file in the destination directory
// and renames it over path. A rename within one directory is atomic, so readers
// see either the old file or the complete new one.
func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	temp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tempName := temp.Name()
	discard := func() {
		_ = temp.Close()
		_ = os.Remove(tempName)
	}
	if _, err := temp.Write(data); err != nil {
		discard()
		return err
	}
	if err := temp.Chmod(mode); err != nil {
		discard()
		return err
	}
	if err := temp.Close(); err != nil {
		_ = os.Remove(tempName)
		return err
	}
	if err := os.Rename(tempName, path); err != nil {
		_ = os.Remove(tempName)
		return err
	}
	return nil
}

// showSecretDialog asks for a password in a compact popup.
func (s *screen) showSecretDialog(title, confirm string, onConfirm func(string)) {
	entry := widget.NewEntry()
	entry.Password = true
	entry.SetPlaceHolder("Password")
	var popup *modal
	confirmBtn := widget.NewButton(confirm, func() {
		popup.Hide()
		onConfirm(entry.Text)
	})
	confirmBtn.Importance = widget.HighImportance
	content := container.NewVBox(
		widget.NewLabel(title),
		entry,
		container.NewHBox(layout.NewSpacer(), widget.NewButton("Cancel", func() { popup.Hide() }), confirmBtn),
	)
	popup = s.showModal(content, fyne.NewSize(textDialogWidth, textDialogHeight))
}
