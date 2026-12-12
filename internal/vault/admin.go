package vault

import (
	"errors"
	"fmt"
	"os"
	"time"
)

// ChangePassword re-encrypts the vault at path under next, with a fresh salt, and
// returns it unlocked. current must open the file; on any error the file is left
// as it was.
func ChangePassword(path, current, next string) (*Vault, error) {
	if err := checkPassword(next); err != nil {
		return nil, err
	}
	opened, err := Open(path, current)
	if err != nil {
		return nil, err
	}
	if err := opened.derive(next, randomBytes(16)); err != nil {
		return nil, err
	}
	if err := opened.Save(); err != nil {
		return nil, err
	}
	return opened, nil
}

// Retire moves the vault at path aside, so a new one can be created, and returns
// where it went. Nothing is deleted: the old file still opens with its password.
func Retire(path string) (string, error) {
	base := path + ".old-" + time.Now().Format("20060102-150405")
	target := base
	for attempt := 2; ; attempt++ {
		_, err := os.Lstat(target)
		if errors.Is(err, os.ErrNotExist) {
			break
		}
		if err != nil {
			return "", fmt.Errorf("vault: check %s: %w", target, err)
		}
		target = fmt.Sprintf("%s-%d", base, attempt)
	}
	if err := os.Rename(path, target); err != nil {
		return "", fmt.Errorf("vault: retire: %w", err)
	}
	return target, nil
}

// Count is the number of stored secrets; zero when locked.
func (v *Vault) Count() int {
	if v.Locked() {
		return 0
	}
	return len(v.data)
}

// checkPassword applies the rule every new master password has to meet.
func checkPassword(password string) error {
	if len(password) < 8 {
		return errors.New("vault: the master password needs at least 8 characters")
	}
	return nil
}
