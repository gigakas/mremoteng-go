package profiles

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestLock_SecondHolder_IsRefusedUntilRelease(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new", "profiles.json")
	release, err := Lock(path)
	if err != nil {
		t.Fatalf("first Lock: %v", err)
	}

	if _, err := Lock(path); !errors.Is(err, ErrStoreInUse) {
		t.Errorf("second Lock error = %v, want ErrStoreInUse", err)
	}
	if err := release(); err != nil {
		t.Fatalf("release: %v", err)
	}
	again, err := Lock(path)
	if err != nil {
		t.Fatalf("Lock after release: %v", err)
	}
	if err := again(); err != nil {
		t.Errorf("release: %v", err)
	}
}
