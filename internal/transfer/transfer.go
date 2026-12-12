// Package transfer maps mRemoteNG connection files (XML and CSV) to and from the
// native profile model. It never writes to the imported file and never carries
// imported passwords into the native store.
package transfer

import (
	"errors"
	"fmt"
	"strings"

	"github.com/mRemoteNG/mremoteng-go/internal/connection"
	"github.com/mRemoteNG/mremoteng-go/internal/profiles"
	"github.com/mRemoteNG/mremoteng-go/internal/serialize/csv"
	connectionxml "github.com/mRemoteNG/mremoteng-go/internal/serialize/xml"
)

// Format identifies a supported file format.
type Format string

const (
	FormatXML Format = "XML"
	FormatCSV Format = "CSV"
)

// Preview is what an import would add, before anything is written.
type Preview struct {
	Format      Format
	Profiles    []profiles.Profile
	Folders     []string
	Unsupported int
	Dropped     int
	// Encrypted reports that the source XML needed a password of its own. Every
	// XML file carries an encrypted Protected marker, so its presence says nothing.
	Encrypted bool
}

// ExportResult is an encoded export together with the profiles it skipped
// because the connection model has no counterpart for their protocol.
type ExportResult struct {
	Data    []byte
	Skipped []profiles.Profile
}

// ErrNeedPassword means the file is protected and no usable password was given.
var ErrNeedPassword = errors.New("transfer: the file is protected; a password is required")

// ReadXML parses an mRemoteNG connection file.
func ReadXML(data []byte, password string) (Preview, error) {
	document, err := connectionxml.Deserialize(data, connectionxml.Options{Password: []byte(password)})
	if err != nil {
		if errors.Is(err, connectionxml.ErrAuthentication) {
			if password == "" {
				return Preview{Format: FormatXML}, ErrNeedPassword
			}
			return Preview{Format: FormatXML, Encrypted: true}, fmt.Errorf("transfer: decrypt: %w", err)
		}
		return Preview{Format: FormatXML}, err
	}
	preview := Preview{Format: FormatXML, Encrypted: password != ""}
	preview.collect(document.Root, "")
	return preview, nil
}

// ReadCSV parses an mRemoteNG CSV export.
func ReadCSV(data []byte) (Preview, error) {
	root, err := csv.Deserialize(data)
	if err != nil {
		return Preview{Format: FormatCSV}, err
	}
	preview := Preview{Format: FormatCSV}
	preview.collect(root, "")
	return preview, nil
}

// collect walks a connection tree, turning containers into folder paths.
func (p *Preview) collect(node connection.Node, parent string) {
	base := node.Base()
	values := base.Raw
	switch node.Kind() {
	case connection.NodeKindRoot:
		for _, child := range children(node) {
			p.collect(child, parent)
		}
		return
	case connection.NodeKindContainer:
		folder := joinFolder(parent, sanitizeSegment(values.Name))
		if folder != "" {
			p.Folders = append(p.Folders, folder)
		}
		for _, child := range children(node) {
			p.collect(child, folder)
		}
		return
	}

	protocol, supported := nativeProtocol(values.Protocol)
	if !supported {
		p.Unsupported++
		return
	}
	if values.Password != "" {
		p.Dropped++
	}
	profile, err := importedProfile(values, protocol, parent)
	if err != nil {
		// Unusable rows are reported instead of silently stored broken.
		p.Unsupported++
		return
	}
	p.Profiles = append(p.Profiles, profile)
}

// importedProfile converts a supported connection into a native profile.
func importedProfile(values connection.ConnectionValues, protocol profiles.Protocol, folder string) (profiles.Profile, error) {
	id, err := profiles.NewID()
	if err != nil {
		return profiles.Profile{}, err
	}
	port := values.Port
	if port == 0 {
		port = profiles.DefaultPort(protocol)
	}
	profile := profiles.Profile{
		ID:       id,
		Name:     strings.TrimSpace(values.Name),
		Folder:   folder,
		Protocol: protocol,
		Host:     strings.TrimSpace(values.Hostname),
		Port:     port,
		Username: strings.TrimSpace(values.Username),
		Domain:   strings.TrimSpace(values.Domain),
	}
	if profile.Name == "" {
		profile.Name = "Imported connection"
	}
	return profile, profile.Validate()
}

// children returns the direct children of a node.
func children(node connection.Node) []connection.Node {
	container, ok := node.(*connection.ContainerInfo)
	if !ok {
		return nil
	}
	return container.Children()
}

// joinFolder appends a sanitised segment to a folder path.
func joinFolder(parent, segment string) string {
	if segment == "" {
		return parent
	}
	if parent == "" {
		return segment
	}
	return parent + "/" + segment
}

// sanitizeSegment makes a container name usable as a folder path segment.
func sanitizeSegment(name string) string {
	name = strings.TrimSpace(name)
	name = strings.ReplaceAll(name, "/", "-")
	replacer := strings.NewReplacer("\n", " ", "\r", " ", "\t", " ")
	name = replacer.Replace(name)
	if _, err := profiles.FolderSegments(name); err != nil {
		return "Imported folder"
	}
	return name
}

// nativeProtocol maps mRemoteNG protocol names to the native protocols they
// correspond to. A protocol without a native counterpart stays unsupported.
func nativeProtocol(protocol connection.ProtocolType) (profiles.Protocol, bool) {
	switch protocol {
	case connection.ProtocolSSH1, connection.ProtocolSSH2, connection.ProtocolTerminal:
		return profiles.SSH, true
	case connection.ProtocolRDP:
		return profiles.RDP, true
	case connection.ProtocolVNC:
		return profiles.VNC, true
	case connection.ProtocolTelnet:
		return profiles.TELNET, true
	case connection.ProtocolRAW:
		return profiles.RAW, true
	case connection.ProtocolRlogin:
		return profiles.RLOGIN, true
	case connection.ProtocolHTTP:
		return profiles.HTTP, true
	case connection.ProtocolSerial:
		return profiles.SERIAL, true
	default:
		return "", false
	}
}

// WriteXML exports profiles and folders as a v2.8 connection file. An empty
// password produces an unprotected file. Folder defaults are applied to
// inherited values; ExportXML additionally reports skipped profiles.
func WriteXML(all []profiles.Profile, folders []string, password string, defaults ...profiles.FolderDefault) ([]byte, error) {
	result, err := ExportXML(all, folders, password, defaults)
	if err != nil {
		return nil, err
	}
	return result.Data, nil
}

// ExportXML writes the same file as WriteXML and reports the profiles whose
// protocol has no counterpart in the connection model; they are left out rather
// than exported as a different protocol.
func ExportXML(all []profiles.Profile, folders []string, password string, defaults []profiles.FolderDefault) (ExportResult, error) {
	root, skipped, err := buildTree(all, folders, defaults)
	if err != nil {
		return ExportResult{}, err
	}
	document := &connectionxml.Document{Root: root, Metadata: connectionxml.Metadata{Name: "Connections", ConfVersion: "2.8"}}
	data, err := connectionxml.Serialize(document, connectionxml.SerializeOptions{Password: []byte(password)})
	if err != nil {
		return ExportResult{Skipped: skipped}, err
	}
	return ExportResult{Data: data, Skipped: skipped}, nil
}

// WriteCSV exports profiles and folders in the mRemoteNG CSV layout. Folder
// defaults are applied to inherited values; ExportCSV additionally reports
// skipped profiles.
func WriteCSV(all []profiles.Profile, folders []string, defaults ...profiles.FolderDefault) ([]byte, error) {
	result, err := ExportCSV(all, folders, defaults)
	if err != nil {
		return nil, err
	}
	return result.Data, nil
}

// ExportCSV writes the same file as WriteCSV and reports the profiles whose
// protocol has no counterpart in the connection model.
func ExportCSV(all []profiles.Profile, folders []string, defaults []profiles.FolderDefault) (ExportResult, error) {
	root, skipped, err := buildTree(all, folders, defaults)
	if err != nil {
		return ExportResult{}, err
	}
	data, err := csv.Serialize(root, csv.SerializeOptions{})
	if err != nil {
		return ExportResult{}, err
	}
	return ExportResult{Data: data, Skipped: skipped}, nil
}

// buildTree recreates a connection tree from native profiles and folders. The
// folder defaults are applied first so an inherited value is exported resolved.
func buildTree(all []profiles.Profile, folders []string, defaults []profiles.FolderDefault) (*connection.ContainerInfo, []profiles.Profile, error) {
	root, err := connection.NewRootInfo()
	if err != nil {
		return nil, nil, err
	}
	containers := map[string]*connection.ContainerInfo{"": root}
	for _, folder := range folders {
		if _, err := ensureContainer(root, containers, folder); err != nil {
			return nil, nil, err
		}
	}
	var skipped []profiles.Profile
	for _, profile := range all {
		protocol, mapped := treeProtocol(profile.Protocol)
		if !mapped {
			skipped = append(skipped, profile)
			continue
		}
		if err := addProfile(root, containers, profiles.Resolve(profile, defaults), protocol); err != nil {
			return nil, nil, err
		}
	}
	return root, skipped, nil
}

// addProfile places one resolved profile under its folder.
func addProfile(root *connection.ContainerInfo, containers map[string]*connection.ContainerInfo, profile profiles.Profile, protocol connection.ProtocolType) error {
	parent, err := ensureContainer(root, containers, profile.Folder)
	if err != nil {
		return err
	}
	info, err := connection.NewConnectionInfoWithID(profile.ID)
	if err != nil {
		return err
	}
	port := profile.Port
	if port == 0 {
		// An inherited port with no folder default would otherwise be exported unset.
		port = profiles.DefaultPort(profile.Protocol)
	}
	info.Raw.Name = profile.Name
	info.Raw.Hostname = profile.Host
	info.Raw.Port = port
	info.Raw.Username = profile.Username
	info.Raw.Domain = profile.Domain
	info.Raw.Protocol = protocol
	return parent.AddChild(info)
}

// treeProtocol maps a native protocol to the connection protocol that matches
// it, and reports false when the connection model has no counterpart.
func treeProtocol(protocol profiles.Protocol) (connection.ProtocolType, bool) {
	switch protocol {
	case profiles.SSH:
		return connection.ProtocolSSH2, true
	case profiles.RDP:
		return connection.ProtocolRDP, true
	case profiles.VNC:
		return connection.ProtocolVNC, true
	case profiles.TELNET:
		return connection.ProtocolTelnet, true
	case profiles.RAW:
		return connection.ProtocolRAW, true
	case profiles.RLOGIN:
		return connection.ProtocolRlogin, true
	case profiles.HTTP:
		return connection.ProtocolHTTP, true
	case profiles.SERIAL:
		return connection.ProtocolSerial, true
	default:
		return "", false
	}
}

// ensureContainer returns the container for a folder path, creating it and its
// ancestors when needed.
func ensureContainer(root *connection.ContainerInfo, known map[string]*connection.ContainerInfo, folder string) (*connection.ContainerInfo, error) {
	if folder == "" {
		return root, nil
	}
	if container, ok := known[folder]; ok {
		return container, nil
	}
	segments, err := profiles.FolderSegments(folder)
	if err != nil {
		return nil, err
	}
	parent := root
	path := ""
	for _, segment := range segments {
		if path == "" {
			path = segment
		} else {
			path += "/" + segment
		}
		if container, ok := known[path]; ok {
			parent = container
			continue
		}
		container, err := connection.NewContainerInfo()
		if err != nil {
			return nil, err
		}
		container.Base().Raw.Name = segment
		if err := parent.AddChild(container); err != nil {
			return nil, err
		}
		known[path] = container
		parent = container
	}
	return parent, nil
}
