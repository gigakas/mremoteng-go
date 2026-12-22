package ui

import (
	"path/filepath"
	"testing"

	"fyne.io/fyne/v2/test"

	"github.com/mRemoteNG/mremoteng-go/internal/vault"
)

func screenWithVault(t *testing.T) *screen {
	t.Helper()
	s := newTestScreen(t, &fakeStore{})
	s.vaultPath = filepath.Join(t.TempDir(), "secrets.json")
	s.createVault("old-password")
	return s
}

func TestResetForm_Button_NeedsTheExactWord(t *testing.T) {
	test.NewTempApp(t)
	confirmed := 0
	entry, button := newResetForm(func() { confirmed++ })

	for _, typed := range []string{"", "reset", "RESE"} {
		entry.SetText(typed)
		test.Tap(button)
	}
	if confirmed != 0 {
		t.Fatalf("reset ran %d times without the word", confirmed)
	}
	entry.SetText(resetWord)
	test.Tap(button)
	if confirmed != 1 {
		t.Errorf("confirmed = %d, want 1", confirmed)
	}
}

func TestResetVault_Unlocked_LocksAndRetiresTheFile(t *testing.T) {
	s := screenWithVault(t)

	s.resetVault()

	if !s.vault.Locked() || vault.Exists(s.vaultPath) {
		t.Errorf("locked = %v, file present = %v", s.vault.Locked(), vault.Exists(s.vaultPath))
	}
}

func TestChangeMasterPassword_Mismatch_KeepsTheOldPassword(t *testing.T) {
	s := screenWithVault(t)

	s.changeMasterPassword("old-password", "new-password", "new-passwore")

	if _, err := vault.Open(s.vaultPath, "old-password"); err != nil {
		t.Errorf("the old password stopped working: %v", err)
	}
}

func TestChangeMasterPassword_LockedVault_ChangesItAndStaysLocked(t *testing.T) {
	s := screenWithVault(t)
	s.lockVault()

	s.changeMasterPassword("old-password", "new-password", "new-password")

	if _, err := vault.Open(s.vaultPath, "new-password"); err != nil {
		t.Errorf("the new password does not open the vault: %v", err)
	}
	if !s.vault.Locked() {
		t.Error("changing the password unlocked the vault")
	}
}

func TestVaultDialogs_Open_WithoutPanicking(t *testing.T) {
	s := screenWithVault(t)

	s.requestVault()
	s.requestPasswordChange()
	s.requestVaultReset()
}
