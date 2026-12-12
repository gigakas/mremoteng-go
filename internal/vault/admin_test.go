package vault

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func savedVault(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "secrets.json")
	created, err := Create(path, "old-password")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := created.Set("id-1", "secret"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if err := created.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	return path
}

func TestChangePassword_Valid_KeepsSecretsUnderTheNewPassword(t *testing.T) {
	path := savedVault(t)

	changed, err := ChangePassword(path, "old-password", "new-password")
	if err != nil {
		t.Fatalf("ChangePassword: %v", err)
	}

	if changed.Count() != 1 {
		t.Errorf("Count = %d, want 1", changed.Count())
	}
	if _, err := Open(path, "old-password"); !errors.Is(err, ErrWrongPassword) {
		t.Errorf("old password error = %v, want ErrWrongPassword", err)
	}
	reopened, err := Open(path, "new-password")
	if err != nil {
		t.Fatalf("Open with the new password: %v", err)
	}
	if secret, _ := reopened.Get("id-1"); secret != "secret" {
		t.Errorf("secret = %q after the change", secret)
	}
}

func TestChangePassword_Rejected_LeavesTheFileUntouched(t *testing.T) {
	cases := map[string][2]string{
		"wrong current password": {"not-the-password", "new-password"},
		"new password too short": {"old-password", "short"},
	}
	for name, passwords := range cases {
		t.Run(name, func(t *testing.T) {
			path := savedVault(t)
			before, _ := os.ReadFile(path)

			_, err := ChangePassword(path, passwords[0], passwords[1])

			after, _ := os.ReadFile(path)
			if err == nil || string(after) != string(before) {
				t.Errorf("err = %v, file changed = %v", err, string(after) != string(before))
			}
		})
	}
}

func TestRetire_Twice_KeepsBothOldFiles(t *testing.T) {
	path := savedVault(t)
	first, err := Retire(path)
	if err != nil {
		t.Fatalf("Retire: %v", err)
	}
	if Exists(path) {
		t.Fatal("the vault is still in place")
	}
	if _, err := Open(first, "old-password"); err != nil {
		t.Errorf("the retired file does not open: %v", err)
	}
	if _, err := Create(path, "another-password"); err != nil {
		t.Fatalf("Create after Retire: %v", err)
	}
	if err := os.WriteFile(path, []byte("second"), 0o600); err != nil {
		t.Fatal(err)
	}

	second, err := Retire(path)

	if err != nil || second == first || !Exists(first) {
		t.Errorf("second = %q (first %q), err = %v", second, first, err)
	}
}
