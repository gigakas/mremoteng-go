package ui

import (
	"fmt"

	"github.com/mRemoteNG/mremoteng-go/internal/profiles"
)

// Open tabs, the credential vault and the folder settings all refer to what is
// in the store. These helpers keep them in step after the store changes.

// syncPanels gives every open pane the stored version of its connection, so a
// move, a rename or an edit applies to the next Connect. Temporary connections
// are not in the store and keep their own copy.
func (s *screen) syncPanels() {
	refreshTabs := false
	for id := range s.panels {
		profile, known := s.profileByID(id)
		if !known {
			continue
		}
		for _, panel := range s.tabPanels(id) {
			panel.syncProfile(profile)
		}
		if tab := s.openTabs[id]; tab != nil && tab.Text != profile.Name {
			previous := tab.Text
			s.updateTabTitle(tab, profile.Name)
			refreshTabs = refreshTabs || tab.Text != previous
		}
	}
	if refreshTabs {
		s.tabs.Refresh()
	}
}

func (p *sessionPanel) syncProfile(profile profiles.Profile) {
	p.profile = profile
	if p.nameLabel != nil {
		p.nameLabel.SetText(profile.Name)
		p.hostLabel.SetText(fmt.Sprintf("%s:%d", profile.Host, profile.Port))
	}
	// Assign directly: SetChecked would run the write callback again.
	if p.rdpLegacy != nil && p.rdpLegacy.Checked != profile.RDP.LegacyTLS {
		p.rdpLegacy.Checked = profile.RDP.LegacyTLS
		p.rdpLegacy.Refresh()
	}
	if p.rdpCert != nil && p.rdpCert.Checked != profile.RDP.IgnoreCertificate {
		p.rdpCert.Checked = profile.RDP.IgnoreCertificate
		p.rdpCert.Refresh()
	}
}

// forgetSecrets removes the stored passwords of deleted connections. A locked
// vault cannot be rewritten, so it keeps them.
func (s *screen) forgetSecrets(ids ...string) {
	if s.vault.Locked() || len(ids) == 0 {
		return
	}
	for _, id := range ids {
		s.vault.Delete(id)
	}
	if err := s.vault.Save(); err != nil {
		s.setProblem("The connection was deleted, but its password is still in the vault: " + err.Error())
	}
}

// connectionIDs lists the ids of every stored connection.
func (w *workspace) connectionIDs() []string {
	ids := make([]string, 0, len(w.profiles))
	for _, profile := range w.profiles {
		ids = append(ids, profile.ID)
	}
	return ids
}

// connectionsWithin lists the ids of the connections inside folder.
func (w *workspace) connectionsWithin(folder string) []string {
	var ids []string
	for _, profile := range w.profiles {
		if withinFolder(profile.Folder, folder) {
			ids = append(ids, profile.ID)
		}
	}
	return ids
}

// folderSettings is everything the workspace keeps under a folder path besides
// the folder itself and its connections.
type folderSettings struct {
	defaults  []profiles.FolderDefault
	collapsed map[string]bool
	order     []string
}

// rebaseSettings returns the settings with every path under old moved to
// replacement, or dropped when replacement is empty. Settings left under a path
// that no longer exists would be inherited by a new folder of the same name.
func (w *workspace) rebaseSettings(old, replacement string) folderSettings {
	move := func(path string) (string, bool) {
		if !withinFolder(path, old) {
			return path, true
		}
		if replacement == "" {
			return "", false
		}
		return replaceFolderPrefix(path, old, replacement), true
	}
	next := folderSettings{collapsed: map[string]bool{}}
	for _, item := range w.defaults {
		if path, keep := move(item.Path); keep {
			item.Path = path
			next.defaults = append(next.defaults, item)
		}
	}
	for folder, collapsed := range w.collapsed {
		if path, keep := move(folder); keep {
			next.collapsed[path] = collapsed
		}
	}
	for _, uid := range w.order {
		if !isFolderUID(uid) {
			next.order = append(next.order, uid)
		} else if path, keep := move(uid[len(folderPrefix):]); keep {
			next.order = append(next.order, folderUID(path))
		}
	}
	return next
}

// commitFolders writes a folder change together with its settings, and replaces
// the in-memory state only once the write succeeded.
func (w *workspace) commitFolders(profs []profiles.Profile, folders []string, settings folderSettings) error {
	document := w.documentWithDefaults(profs, folders, settings.defaults)
	document.Collapsed = collapsedList(settings.collapsed)
	document.Order = settings.order
	if err := w.store.Save(document); err != nil {
		return err
	}
	w.profiles, w.folders = profs, folders
	w.defaults, w.collapsed, w.order = settings.defaults, settings.collapsed, settings.order
	return nil
}
