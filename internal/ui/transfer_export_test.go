package ui

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mRemoteNG/mremoteng-go/internal/profiles"
)

func TestExportPath_AddsExtensionAndRejectsSeparators(t *testing.T) {
	dir := t.TempDir()
	path, err := exportPath(dir, " connections ", ".xml")
	if err != nil || path != filepath.Join(dir, "connections.xml") {
		t.Fatalf("exportPath = %q, %v; want the extension added", path, err)
	}
	// A name that already carries the extension keeps it as typed, including case.
	path, err = exportPath(dir, "backup.CSV", ".csv")
	if err != nil || path != filepath.Join(dir, "backup.CSV") {
		t.Fatalf("exportPath = %q, %v; want the name unchanged", path, err)
	}
	for _, name := range []string{"", "  ", ".", "..", "sub/connections.xml", `sub\connections.xml`} {
		if _, err := exportPath(dir, name, ".xml"); err == nil {
			t.Errorf("exportPath accepted %q, want a refusal", name)
		}
	}
}

func TestWriteFileAtomic_ReplacesTheFileAndLeavesNoTemporaryFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "connections.xml")
	if err := os.WriteFile(path, []byte("old export"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := writeFileAtomic(path, []byte("new export"), 0o600); err != nil {
		t.Fatalf("writeFileAtomic: %v", err)
	}

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "new export" {
		t.Fatalf("content = %q, want the new export", content)
	}
	// The temporary file must be renamed away, never left beside the export.
	leftovers, err := filepath.Glob(filepath.Join(dir, "*.tmp*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(leftovers) != 0 {
		t.Fatalf("temporary files left behind: %v", leftovers)
	}
}

func TestExportConnections_BuildFailure_KeepsTheExistingFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "connections.xml")
	if err := os.WriteFile(path, []byte("previous export"), 0o640); err != nil {
		t.Fatal(err)
	}

	err := exportConnections(path, func() ([]byte, error) {
		return nil, errors.New("the password could not be applied")
	})
	if err == nil {
		t.Fatal("exportConnections reported success after a failed build")
	}
	content, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(content) != "previous export" {
		t.Fatalf("existing export = %q, want it untouched after a failed build", content)
	}
}

func TestExportConnections_Success_ReplacesTheExistingFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "connections.csv")
	if err := os.WriteFile(path, []byte("previous export"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := exportConnections(path, func() ([]byte, error) { return []byte("fresh export"), nil }); err != nil {
		t.Fatalf("exportConnections: %v", err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "fresh export" {
		t.Fatalf("content = %q, want the fresh export", content)
	}
}

func TestScreen_RequestExport_StoreFailedToLoad_RefusesBeforeAsking(t *testing.T) {
	s := newTestScreen(t, &fakeStore{loadErr: errors.New("unreadable connections file")})

	s.requestExport(".xml", true)

	if s.modalDepth != 0 {
		t.Fatalf("modal depth = %d, want no dialog for a read-only store", s.modalDepth)
	}
	if !strings.Contains(s.status.Text, "disabled") {
		t.Fatalf("status = %q, want the read-only explanation", s.status.Text)
	}
}

func TestScreen_FinishExport_WritesTheConnectionsAtomically(t *testing.T) {
	connection := sampleProfile(t, "web01", "Production", "SSH", "web01.example.com", 22)
	store := &fakeStore{profiles: []profiles.Profile{connection}, folders: []string{"Production"}}
	s := newTestScreen(t, store)
	path := filepath.Join(t.TempDir(), "connections.xml")
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}

	s.finishExport(path, ".xml", "")

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), "web01") {
		t.Fatalf("export = %q, want the connection in it", content)
	}
	if !strings.Contains(s.status.Text, "Exported 1 connection(s)") {
		t.Fatalf("status = %q, want the export confirmation", s.status.Text)
	}
}
