package transfer

import (
	"testing"

	"github.com/mRemoteNG/mremoteng-go/internal/connection"
	"github.com/mRemoteNG/mremoteng-go/internal/profiles"
	connectionxml "github.com/mRemoteNG/mremoteng-go/internal/serialize/xml"
)

// sampleXML builds a real v2.8 file with one folder and one SSH connection.
func sampleXML(t *testing.T, password string) []byte {
	t.Helper()
	root, err := connection.NewRootInfo()
	if err != nil {
		t.Fatalf("root: %v", err)
	}
	folder, err := connection.NewContainerInfo()
	if err != nil {
		t.Fatalf("folder: %v", err)
	}
	folder.Base().Raw.Name = "Production"
	if err := root.AddChild(folder); err != nil {
		t.Fatalf("add folder: %v", err)
	}
	info, err := connection.NewConnectionInfoWithID("22222222-2222-4222-8222-222222222222")
	if err != nil {
		t.Fatalf("connection: %v", err)
	}
	info.Raw.Name = "web01"
	info.Raw.Hostname = "web01.example.com"
	info.Raw.Port = 22
	info.Raw.Username = "deploy"
	info.Raw.Password = "secret"
	info.Raw.Protocol = connection.ProtocolSSH2
	if err := folder.AddChild(info); err != nil {
		t.Fatalf("add connection: %v", err)
	}
	data, err := connectionxml.Serialize(&connectionxml.Document{Root: root}, connectionxml.SerializeOptions{Password: []byte(password)})
	if err != nil {
		t.Fatalf("serialize fixture: %v", err)
	}
	return data
}

func TestReadXML_FolderTree_MapsSupportedConnections(t *testing.T) {
	preview, err := ReadXML(sampleXML(t, ""), "")
	if err != nil {
		t.Fatalf("ReadXML: %v", err)
	}
	if len(preview.Profiles) != 1 {
		t.Fatalf("profiles = %d, want 1", len(preview.Profiles))
	}
	profile := preview.Profiles[0]
	if profile.Name != "web01" || profile.Host != "web01.example.com" || profile.Port != 22 {
		t.Errorf("profile = %+v", profile)
	}
	if profile.Protocol != profiles.SSH {
		t.Errorf("protocol = %q, want SSH", profile.Protocol)
	}
	if profile.Folder != "Production" {
		t.Errorf("folder = %q, want Production", profile.Folder)
	}
	if profile.Username != "deploy" {
		t.Errorf("username = %q", profile.Username)
	}
	if profile.ID == "" {
		t.Error("imported profile has no ID")
	}
	if len(preview.Folders) != 1 || preview.Folders[0] != "Production" {
		t.Errorf("folders = %v", preview.Folders)
	}
}

func TestReadXML_PasswordIsCountedAndNeverCarried(t *testing.T) {
	preview, err := ReadXML(sampleXML(t, ""), "")
	if err != nil {
		t.Fatalf("ReadXML: %v", err)
	}
	if preview.Dropped != 1 {
		t.Errorf("dropped = %d, want the source password counted", preview.Dropped)
	}
	if preview.Profiles[0].Username == "secret" {
		t.Error("password leaked into another field")
	}
}

func TestReadXML_UnsupportedProtocolIsSkipped(t *testing.T) {
	root, _ := connection.NewRootInfo()
	info, _ := connection.NewConnectionInfoWithID("55555555-5555-4555-8555-555555555555")
	info.Raw.Name = "helpdesk"
	info.Raw.Hostname = "helpdesk.example.com"
	info.Raw.Port = 0
	info.Raw.Protocol = connection.ProtocolAnyDesk
	_ = root.AddChild(info)
	data, err := connectionxml.Serialize(&connectionxml.Document{Root: root}, connectionxml.SerializeOptions{})
	if err != nil {
		t.Fatalf("serialize: %v", err)
	}
	preview, err := ReadXML(data, "")
	if err != nil {
		t.Fatalf("ReadXML: %v", err)
	}
	if len(preview.Profiles) != 0 || preview.Unsupported != 1 {
		t.Fatalf("preview = %+v, want the AnyDesk row skipped", preview)
	}
}

func TestReadXML_ProtectedFileNeedsPassword(t *testing.T) {
	_, err := ReadXML(sampleXML(t, "master-password"), "")
	if err == nil {
		t.Fatal("ReadXML succeeded on a protected file without a password")
	}
	preview, err := ReadXML(sampleXML(t, "master-password"), "master-password")
	if err != nil {
		t.Fatalf("ReadXML with password: %v", err)
	}
	if len(preview.Profiles) != 1 {
		t.Fatalf("profiles = %d, want 1", len(preview.Profiles))
	}
}

func TestWriteXML_RoundTripsThroughTheSerializer(t *testing.T) {
	profile := profiles.Profile{ID: "33333333-3333-4333-8333-333333333333", Name: "web01", Folder: "Production",
		Protocol: profiles.SSH, Host: "web01.example.com", Port: 22, Username: "deploy"}
	data, err := WriteXML([]profiles.Profile{profile}, []string{"Production"}, "")
	if err != nil {
		t.Fatalf("WriteXML: %v", err)
	}
	document, err := connectionxml.Deserialize(data, connectionxml.Options{})
	if err != nil {
		t.Fatalf("deserialize export: %v", err)
	}
	if document.Metadata.ConfVersion != "2.8" {
		t.Errorf("version = %q, want 2.8", document.Metadata.ConfVersion)
	}
	if nodes := document.Root.Descendants(); len(nodes) != 2 {
		t.Fatalf("nodes = %d, want a folder and a connection", len(nodes))
	}
	preview, err := ReadXML(data, "")
	if err != nil {
		t.Fatalf("ReadXML of our own export: %v", err)
	}
	if len(preview.Profiles) != 1 || preview.Profiles[0].Folder != "Production" {
		t.Fatalf("round trip = %+v", preview)
	}
}

func TestWriteCSV_RoundTripsThroughTheSerializer(t *testing.T) {
	profile := profiles.Profile{ID: "44444444-4444-4444-8444-444444444444", Name: "desk01",
		Protocol: profiles.RDP, Host: "desk01.example.com", Port: 3389}
	data, err := WriteCSV([]profiles.Profile{profile}, nil)
	if err != nil {
		t.Fatalf("WriteCSV: %v", err)
	}
	preview, err := ReadCSV(data)
	if err != nil {
		t.Fatalf("ReadCSV of our own export: %v", err)
	}
	if len(preview.Profiles) != 1 || preview.Profiles[0].Name != "desk01" {
		t.Fatalf("preview = %+v", preview)
	}
	if preview.Profiles[0].Protocol != profiles.RDP {
		t.Errorf("protocol = %q, want RDP", preview.Profiles[0].Protocol)
	}
}

type nativeExportCase struct {
	protocol profiles.Protocol
	host     string
	port     int
}

func nativeExportCases() []nativeExportCase {
	return []nativeExportCase{
		{profiles.SSH, "ssh.example.com", 22},
		{profiles.RDP, "rdp.example.com", 3389},
		{profiles.VNC, "vnc.example.com", 5900},
		{profiles.TELNET, "telnet.example.com", 23},
		{profiles.RAW, "raw.example.com", 23},
		{profiles.RLOGIN, "rlogin.example.com", 513},
		{profiles.HTTP, "http.example.com", 80},
		{profiles.SERIAL, "/dev/ttyS0", 0},
	}
}

func TestWriteXML_EveryNativeProtocol_RoundTripsWithoutSubstitution(t *testing.T) {
	for _, test := range nativeExportCases() {
		test := test
		t.Run(string(test.protocol), func(t *testing.T) {
			id, err := profiles.NewID()
			if err != nil {
				t.Fatalf("NewID: %v", err)
			}
			profile := profiles.Profile{ID: id, Name: "endpoint", Protocol: test.protocol, Host: test.host, Port: test.port}
			data, err := WriteXML([]profiles.Profile{profile}, nil, "")
			if err != nil {
				t.Fatalf("WriteXML: %v", err)
			}
			preview, err := ReadXML(data, "")
			if err != nil {
				t.Fatalf("ReadXML: %v", err)
			}
			if len(preview.Profiles) != 1 {
				t.Fatalf("profiles = %d, want the exported connection back", len(preview.Profiles))
			}
			if got := preview.Profiles[0].Protocol; got != test.protocol {
				t.Fatalf("protocol = %q, want %q", got, test.protocol)
			}
		})
	}
}

func TestWriteCSV_EveryNativeProtocol_RoundTripsWithoutSubstitution(t *testing.T) {
	for _, test := range nativeExportCases() {
		test := test
		t.Run(string(test.protocol), func(t *testing.T) {
			id, err := profiles.NewID()
			if err != nil {
				t.Fatalf("NewID: %v", err)
			}
			profile := profiles.Profile{ID: id, Name: "endpoint", Protocol: test.protocol, Host: test.host, Port: test.port}
			data, err := WriteCSV([]profiles.Profile{profile}, nil)
			if err != nil {
				t.Fatalf("WriteCSV: %v", err)
			}
			preview, err := ReadCSV(data)
			if err != nil {
				t.Fatalf("ReadCSV: %v", err)
			}
			if len(preview.Profiles) != 1 {
				t.Fatalf("profiles = %d, want the exported connection back", len(preview.Profiles))
			}
			if got := preview.Profiles[0].Protocol; got != test.protocol {
				t.Fatalf("protocol = %q, want %q", got, test.protocol)
			}
		})
	}
}

func inheritedProfile(t *testing.T) profiles.Profile {
	t.Helper()
	id, err := profiles.NewID()
	if err != nil {
		t.Fatalf("NewID: %v", err)
	}
	return profiles.Profile{ID: id, Name: "web01", Protocol: profiles.SSH,
		Folder: "Team/Prod", Host: "web01.example.com", Port: 0,
		InheritUsername: true, InheritPort: true}
}

func TestWriteXML_InheritedValues_AppliesFolderDefaults(t *testing.T) {
	profile := inheritedProfile(t)
	defaults := []profiles.FolderDefault{{Path: "Team", Username: "team-user", Port: 2222}}
	data, err := WriteXML([]profiles.Profile{profile}, []string{"Team", "Team/Prod"}, "", defaults...)
	if err != nil {
		t.Fatalf("WriteXML: %v", err)
	}
	preview, err := ReadXML(data, "")
	if err != nil {
		t.Fatalf("ReadXML: %v", err)
	}
	if len(preview.Profiles) != 1 {
		t.Fatalf("profiles = %d, want 1", len(preview.Profiles))
	}
	got := preview.Profiles[0]
	if got.Username != "team-user" {
		t.Errorf("username = %q, want the folder default", got.Username)
	}
	if got.Port != 2222 {
		t.Errorf("port = %d, want the folder default", got.Port)
	}
}

func TestWriteCSV_InheritedValues_AppliesFolderDefaults(t *testing.T) {
	profile := inheritedProfile(t)
	defaults := []profiles.FolderDefault{{Path: "Team", Username: "team-user", Port: 2222}}
	data, err := WriteCSV([]profiles.Profile{profile}, []string{"Team", "Team/Prod"}, defaults...)
	if err != nil {
		t.Fatalf("WriteCSV: %v", err)
	}
	preview, err := ReadCSV(data)
	if err != nil {
		t.Fatalf("ReadCSV: %v", err)
	}
	if len(preview.Profiles) != 1 {
		t.Fatalf("profiles = %d, want 1", len(preview.Profiles))
	}
	got := preview.Profiles[0]
	if got.Username != "team-user" {
		t.Errorf("username = %q, want the folder default", got.Username)
	}
	if got.Port != 2222 {
		t.Errorf("port = %d, want the folder default", got.Port)
	}
}

func TestExportXML_UnmappedProtocol_IsSkippedAndReported(t *testing.T) {
	profile := profiles.Profile{ID: "66666666-6666-4666-8666-666666666666", Name: "legacy",
		Protocol: "FTP", Host: "files.example.com", Port: 21}
	result, err := ExportXML([]profiles.Profile{profile}, nil, "", nil)
	if err != nil {
		t.Fatalf("ExportXML: %v", err)
	}
	if len(result.Skipped) != 1 || result.Skipped[0].Protocol != "FTP" {
		t.Fatalf("skipped = %+v, want the unmapped profile reported", result.Skipped)
	}
	preview, err := ReadXML(result.Data, "")
	if err != nil {
		t.Fatalf("ReadXML of the export: %v", err)
	}
	if len(preview.Profiles) != 0 {
		t.Fatalf("profiles = %d, want the unmapped profile left out", len(preview.Profiles))
	}
}

func TestSanitizeSegment_RejectsPathsAndKeepsNames(t *testing.T) {
	if got := sanitizeSegment(" Prod/Web "); got != "Prod-Web" {
		t.Errorf("sanitizeSegment = %q", got)
	}
	if got := sanitizeSegment(".."); got != "Imported folder" {
		t.Errorf("sanitizeSegment = %q, want the fallback", got)
	}
}

func TestWriteXML_RDPDomain_SurvivesImport(t *testing.T) {
	profile := profiles.Profile{ID: "id-1", Name: "Win", Protocol: profiles.RDP, Host: "win.example.com", Port: 3389, Username: "admin", Domain: "CORP"}

	data, err := WriteXML([]profiles.Profile{profile}, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	preview, err := ReadXML(data, "")
	if err != nil {
		t.Fatal(err)
	}

	if len(preview.Profiles) != 1 || preview.Profiles[0].Domain != "CORP" {
		t.Errorf("imported profiles = %+v, want the CORP domain", preview.Profiles)
	}
}

func TestReadXML_Protection_IsReportedOnlyForPasswordFiles(t *testing.T) {
	for _, password := range []string{"", "secret"} {
		data, err := WriteXML(nil, []string{"Team"}, password)
		if err != nil {
			t.Fatal(err)
		}

		preview, err := ReadXML(data, password)

		if err != nil || preview.Encrypted != (password != "") {
			t.Errorf("password %q: Encrypted = %v, err = %v", password, preview.Encrypted, err)
		}
	}
}
