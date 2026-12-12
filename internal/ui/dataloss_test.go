package ui

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/mRemoteNG/mremoteng-go/internal/profiles"
	"github.com/mRemoteNG/mremoteng-go/internal/transfer"
	"github.com/mRemoteNG/mremoteng-go/internal/vault"
)

func TestSave_EditedName_KeepsRDPAndSerialSettings(t *testing.T) {
	profile := sampleProfile(t, "Win", "", "RDP", "win.example.com", 3389)
	profile.RDP = profiles.RDPOptions{LegacyTLS: true, IgnoreCertificate: true}
	profile.Serial = profiles.SerialOptions{Baud: 115200}
	store := &fakeStore{profiles: []profiles.Profile{profile}}
	s := newTestScreen(t, store)
	s.openConnection(profile)

	s.props.name.SetText("Windows")
	s.save()

	saved := store.profiles[0]
	if saved.Name != "Windows" {
		t.Fatalf("name = %q, the edit was not saved (%s)", saved.Name, s.status.Text)
	}
	if !saved.RDP.LegacyTLS || !saved.RDP.IgnoreCertificate || saved.Serial.Baud != 115200 {
		t.Errorf("settings lost on save: rdp=%+v serial=%+v", saved.RDP, saved.Serial)
	}
}

func TestRenameFolder_WithDefaults_MovesThem(t *testing.T) {
	store := &fakeStore{
		folders:  []string{"Old", "Old/Sub"},
		defaults: []profiles.FolderDefault{{Path: "Old", Username: "admin"}, {Path: "Old/Sub", Port: 2222}},
	}
	s := newTestScreen(t, store)

	s.renameFolder("Old", "New")

	got := map[string]profiles.FolderDefault{}
	for _, item := range store.defaults {
		got[item.Path] = item
	}
	if got["New"].Username != "admin" || got["New/Sub"].Port != 2222 || len(got) != 2 {
		t.Errorf("defaults after rename = %+v", store.defaults)
	}
}

func TestDeleteFolder_WithDefaultsAndSecrets_RemovesBoth(t *testing.T) {
	profile := sampleProfile(t, "Box", "Gone", "SSH", "box.example.com", 22)
	store := &fakeStore{
		profiles: []profiles.Profile{profile},
		folders:  []string{"Gone"},
		defaults: []profiles.FolderDefault{{Path: "Gone", Username: "admin"}},
	}
	s := newTestScreen(t, store)
	s.vault = unlockedVault(t, profile.ID)
	guard := &fakeConfirm{accept: true}
	s.confirm = guard.ask
	s.selectedUID = folderUID("Gone")

	s.requestDeleteFolder()

	if len(store.profiles) != 0 {
		t.Fatalf("folder was not deleted: %s", s.status.Text)
	}
	if len(store.defaults) != 0 {
		t.Errorf("defaults left behind: %+v", store.defaults)
	}
	if _, kept := s.vault.Get(profile.ID); kept {
		t.Error("the password of a deleted connection stayed in the vault")
	}
}

func TestPersistRDPToggle_UnsavedConnection_IsNotStored(t *testing.T) {
	store := &fakeStore{}
	s := newTestScreen(t, store)
	panel := s.newSessionPanel(sampleProfile(t, "Quick: host", "", "RDP", "host", 3389))

	panel.rdpCert.SetChecked(true)

	if len(store.profiles) != 0 {
		t.Errorf("a temporary connection was written to the store: %+v", store.profiles)
	}
	if !panel.profile.RDP.IgnoreCertificate {
		t.Error("the choice was not applied to this session")
	}
}

func TestMoveConnection_OpenTab_UsesTheNewFolder(t *testing.T) {
	profile := sampleProfile(t, "Box", "Lab", "SSH", "box.example.com", 22)
	store := &fakeStore{profiles: []profiles.Profile{profile}, folders: []string{"Lab", "Prod"}}
	s := newTestScreen(t, store)
	s.openConnection(profile)

	s.moveConnection(profile, "Prod")

	if got := s.panels[profile.ID].profile.Folder; got != "Prod" {
		t.Errorf("open tab still resolves from folder %q", got)
	}
}

func unlockedVault(t *testing.T, id string) *vault.Vault {
	t.Helper()
	opened, err := vault.Create(filepath.Join(t.TempDir(), "secrets.json"), "master-password")
	if err != nil {
		t.Fatalf("create vault: %v", err)
	}
	if err := opened.Set(id, "stored"); err != nil {
		t.Fatalf("set: %v", err)
	}
	return opened
}

func TestApplyImport_Replace_DropsOldDefaultsAndSecrets(t *testing.T) {
	old := sampleProfile(t, "Old", "Team", "SSH", "old.example.com", 22)
	store := &fakeStore{
		profiles: []profiles.Profile{old},
		folders:  []string{"Team"},
		defaults: []profiles.FolderDefault{{Path: "Team", Username: "admin"}},
	}
	s := newTestScreen(t, store)
	s.vault = unlockedVault(t, old.ID)
	incoming := sampleProfile(t, "New", "Team", "SSH", "new.example.com", 22)

	s.applyImport(transfer.Preview{Profiles: []profiles.Profile{incoming}, Folders: []string{"Team"}}, true)

	if len(store.defaults) != 0 {
		t.Errorf("old folder defaults apply to the imported connections: %+v", store.defaults)
	}
	if _, kept := s.vault.Get(old.ID); kept {
		t.Error("the password of a replaced connection stayed in the vault")
	}
}

func TestBuildExport_InheritedUsername_IsWrittenResolved(t *testing.T) {
	profile := sampleProfile(t, "Box", "Team", "SSH", "box.example.com", 22)
	profile.InheritUsername = true
	s := newTestScreen(t, &fakeStore{
		profiles: []profiles.Profile{profile},
		folders:  []string{"Team"},
		defaults: []profiles.FolderDefault{{Path: "Team", Username: "shared-admin"}},
	})

	data, err := s.buildExport(".csv", "")

	if err != nil || !strings.Contains(string(data), "shared-admin") {
		t.Errorf("export lost the inherited username (err %v)", err)
	}
}

func TestSave_RDPDomain_IsKeptAndUsedToConnect(t *testing.T) {
	profile := sampleProfile(t, "Win", "", "RDP", "win.example.com", 3389)
	profile.Domain = "CORP"
	store := &fakeStore{profiles: []profiles.Profile{profile}}
	s := newTestScreen(t, store)
	s.selected = profile.ID
	s.populate(profile)

	s.save()

	if got := store.profiles[0].Domain; got != "CORP" {
		t.Errorf("Domain = %q after Save, want CORP", got)
	}
	panel := &sessionPanel{screen: s, profile: store.profiles[0]}
	if target := panel.rdpTarget(); target.Domain != "CORP" {
		t.Errorf("RDP target domain = %q, want CORP", target.Domain)
	}
}
