package ui

import (
	"fmt"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"

	"github.com/mRemoteNG/mremoteng-go/internal/vault"
)

// resetWord has to be typed to reset the vault, so a stray click cannot do it.
const resetWord = "RESET"

// vaultAdminRow holds the actions on an existing credential file. They are kept
// apart from Unlock and Create, and are disabled while there is no file.
func (s *screen) vaultAdminRow(hide func()) fyne.CanvasObject {
	change := widget.NewButton("Change password", func() {
		hide()
		s.requestPasswordChange()
	})
	reset := widget.NewButton("Reset vault", func() {
		hide()
		s.requestVaultReset()
	})
	reset.Importance = widget.DangerImportance
	if !vault.Exists(s.vaultPath) {
		change.Disable()
		reset.Disable()
	}
	return container.NewHBox(change, layout.NewSpacer(), reset)
}

// requestPasswordChange asks for the current master password and the new one.
func (s *screen) requestPasswordChange() {
	entries := make([]*widget.Entry, 3)
	for i, hint := range []string{"Current master password", "New master password (min 8 characters)", "Repeat the new password"} {
		entries[i] = widget.NewPasswordEntry()
		entries[i].SetPlaceHolder(hint)
	}
	var popup *modal
	change := widget.NewButton("Change", func() {
		popup.Hide()
		s.changeMasterPassword(entries[0].Text, entries[1].Text, entries[2].Text)
	})
	change.Importance = widget.HighImportance
	content := container.NewVBox(
		widget.NewLabelWithStyle("Change master password", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		entries[0], entries[1], entries[2],
		container.NewHBox(layout.NewSpacer(), widget.NewButton("Cancel", func() { popup.Hide() }), change),
	)
	popup = s.showModal(content, fyne.NewSize(480, 260))
	s.win.Canvas().Focus(entries[0])
}

// changeMasterPassword re-encrypts the vault. A locked vault stays locked.
func (s *screen) changeMasterPassword(current, next, repeated string) {
	if next != repeated {
		s.setProblem("The new passwords do not match; the master password was not changed.")
		return
	}
	changed, err := vault.ChangePassword(s.vaultPath, current, next)
	if err != nil {
		s.setProblem("Could not change the master password: " + err.Error())
		return
	}
	if !s.vault.Locked() {
		s.vault.Lock()
		s.vault = changed
	}
	s.setStatus("Master password changed. Stored passwords were kept.")
}

// newResetForm builds the confirmation of a reset: the button only works once
// resetWord is typed.
func newResetForm(onConfirm func()) (*widget.Entry, *widget.Button) {
	entry := widget.NewEntry()
	entry.SetPlaceHolder("Type " + resetWord + " to confirm")
	button := widget.NewButton("Reset vault", onConfirm)
	button.Importance = widget.DangerImportance
	button.Disable()
	entry.OnChanged = func(text string) {
		if text == resetWord {
			button.Enable()
			return
		}
		button.Disable()
	}
	return entry, button
}

// requestVaultReset explains what a reset loses and asks for the confirmation.
// It does not ask for the master password: a forgotten one is the main reason
// to reset.
func (s *screen) requestVaultReset() {
	lost := "Every stored password"
	if !s.vault.Locked() {
		lost = fmt.Sprintf("The %d stored password(s)", s.vault.Count())
	}
	notice := widget.NewLabel(lost + " will stop being available. Connections are not affected. " +
		"The old file is renamed, not deleted, and still needs its master password.")
	notice.Wrapping = fyne.TextWrapWord
	var popup *modal
	entry, reset := newResetForm(func() {
		popup.Hide()
		if s.resetVault() {
			s.requestVault()
		}
	})
	content := container.NewVBox(
		widget.NewLabelWithStyle("Reset credential vault", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		notice, entry,
		container.NewHBox(layout.NewSpacer(), widget.NewButton("Cancel", func() { popup.Hide() }), reset),
	)
	popup = s.showModal(content, fyne.NewSize(480, 280))
	s.win.Canvas().Focus(entry)
}

// resetVault moves the credential file aside and forgets the unlocked one.
func (s *screen) resetVault() bool {
	retired, err := vault.Retire(s.vaultPath)
	if err != nil {
		s.setProblem("Could not reset the vault: " + err.Error())
		return false
	}
	s.lockVault()
	s.setStatus("Vault reset. The old file was kept as " + retired + ".")
	return true
}
