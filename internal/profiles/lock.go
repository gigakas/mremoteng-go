package profiles

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// ErrStoreInUse means another process holds the lock of a profile store.
var ErrStoreInUse = errors.New("profile store: in use by another instance")

// Lock claims the store at path for this process until release is called or the
// process ends. Every save rewrites the whole document, so a second writer would
// silently discard the changes of the first.
//
// The lock is a flock on a file beside the store: the kernel drops it when the
// process dies, so a crash never leaves the store locked.
func Lock(path string) (release func() error, err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("profile store: create directory: %w", err)
	}
	file, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("profile store: open lock: %w", err)
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		// The lock was not taken, so a close error changes nothing.
		_ = file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrStoreInUse
		}
		return nil, fmt.Errorf("profile store: lock: %w", err)
	}
	return file.Close, nil
}
