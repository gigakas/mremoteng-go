package ssh

// A copy never writes into its destination directly. It fills a temporary file
// next to it and renames that over the destination once every byte arrived, so a
// failed or cancelled transfer leaves whatever was there before untouched.

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"

	"github.com/pkg/sftp"
)

// partPrefix starts the name of a copy that is still in progress.
const partPrefix = ".mremoteng-part-"

// maxLinkHops bounds symlink resolution, as the kernel does.
const maxLinkHops = 40

// posixRename is the OpenSSH extension that replaces the target atomically.
const posixRename = "posix-rename@openssh.com"

func partName() (string, error) {
	suffix := make([]byte, 8)
	if _, err := rand.Read(suffix); err != nil {
		return "", fmt.Errorf("temporary name: %w", err)
	}
	return partPrefix + hex.EncodeToString(suffix), nil
}

// followLinks returns the file a symlink points to, so that replacing it keeps
// the link. The paths are concatenated without cleaning: ".." after a linked
// directory must be resolved by the filesystem, not lexically.
func followLinks(name string, readLink func(string) (string, error), split func(string) (string, string), isAbs func(string) bool) (string, error) {
	for range maxLinkHops {
		destination, err := readLink(name)
		if err != nil {
			return name, nil // not a link, or nothing there yet
		}
		if !isAbs(destination) {
			dir, _ := split(name)
			destination = dir + destination
		}
		name = destination
	}
	return "", fmt.Errorf("%s: too many levels of symbolic links", name)
}

// keepMode gives a temporary file the permissions of the file it will replace. A
// filesystem or server that refuses is tolerated only when the temporary file is
// not more accessible than the original.
func keepMode(want fs.FileMode, chmod func(fs.FileMode) error, stat func() (fs.FileInfo, error)) error {
	chmodErr := chmod(want.Perm())
	if chmodErr == nil {
		return nil
	}
	info, err := stat()
	if err != nil || info.Mode().Perm()&^want.Perm() != 0 {
		return fmt.Errorf("keep permissions %v: %w", want.Perm(), chmodErr)
	}
	return nil
}

// createLocalPart opens the temporary file for a download to localPath and
// returns it together with the path it has to be renamed to.
func createLocalPart(localPath string) (*os.File, string, error) {
	target, err := followLinks(localPath, os.Readlink, filepath.Split, filepath.IsAbs)
	if err != nil {
		return nil, "", err
	}
	existing, err := os.Stat(target)
	if err == nil {
		// A rename would replace a read-only file, so ask for write access first.
		probe, openErr := os.OpenFile(target, os.O_WRONLY, 0)
		if openErr != nil {
			return nil, "", openErr
		}
		_ = probe.Close() // opened only to check access; nothing was written
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, "", err
	}
	name, err := partName()
	if err != nil {
		return nil, "", err
	}
	dir, _ := filepath.Split(target)
	part, err := os.OpenFile(dir+name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
	if err != nil {
		return nil, "", err
	}
	if existing != nil {
		if err := keepMode(existing.Mode(), part.Chmod, part.Stat); err != nil {
			_ = part.Close() // the permissions error is the one worth reporting
			return nil, "", fmt.Errorf("%w%s", err, partialNote(part.Name(), os.Remove(part.Name())))
		}
	}
	return part, target, nil
}

// createRemotePart is createLocalPart for an upload.
func createRemotePart(client *sftp.Client, remotePath string) (*sftp.File, string, error) {
	target, err := followLinks(remotePath, client.ReadLink, path.Split, path.IsAbs)
	if err != nil {
		return nil, "", err
	}
	existing, err := client.Stat(target)
	if err == nil {
		if existing.IsDir() {
			return nil, "", fmt.Errorf("%s is a directory", target)
		}
		probe, openErr := client.OpenFile(target, os.O_WRONLY)
		if openErr != nil {
			return nil, "", openErr
		}
		_ = probe.Close() // opened only to check access; nothing was written
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, "", err
	}
	name, err := partName()
	if err != nil {
		return nil, "", err
	}
	dir, _ := path.Split(target)
	part, err := client.OpenFile(dir+name, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
	if err != nil {
		return nil, "", err
	}
	if existing != nil {
		if err := keepMode(existing.Mode(), part.Chmod, part.Stat); err != nil {
			_ = part.Close() // the permissions error is the one worth reporting
			return nil, "", fmt.Errorf("%w%s", err, partialNote(dir+name, client.Remove(dir+name)))
		}
	}
	return part, target, nil
}

// commitRemote renames a finished upload over its target.
func commitRemote(client *sftp.Client, part, target string) error {
	if _, ok := client.HasExtension(posixRename); ok {
		return client.PosixRename(part, target)
	}
	return swapRemote(client, part, target)
}

// swapRemote replaces target on a server whose rename refuses an existing name:
// the old file is moved aside and restored if the new one cannot take its place.
func swapRemote(client *sftp.Client, part, target string) error {
	renameErr := client.Rename(part, target)
	if renameErr == nil {
		return nil
	}
	name, err := partName()
	if err != nil {
		return err
	}
	dir, _ := path.Split(target)
	backup := dir + name
	if err := client.Rename(target, backup); err != nil {
		return renameErr
	}
	if err := client.Rename(part, target); err != nil {
		if restoreErr := client.Rename(backup, target); restoreErr != nil {
			return fmt.Errorf("%w; the previous file is now %s: %v", err, backup, restoreErr)
		}
		return err
	}
	if err := client.Remove(backup); err != nil {
		return fmt.Errorf("copied, but the previous file remains as %s: %w", backup, err)
	}
	return nil
}
