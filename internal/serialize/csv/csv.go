// Package csv reads and writes the native mRemoteNG semicolon-separated
// connection format.
package csv

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"github.com/mRemoteNG/mremoteng-go/internal/connection"
)

var (
	ErrInvalidTree   = errors.New("csv: invalid connection tree")
	ErrEmptyDocument = errors.New("csv: empty connection document")
	ErrMalformedRow  = errors.New("csv: malformed row")
	ErrInvalidSchema = errors.New("csv: invalid column schema")
)

// maxFolderDepth bounds container nesting. C# files nest a handful of levels; a
// pathological file must not build an arbitrarily deep tree, which would make
// the cycle check quadratic and unbounded the recursion depth.
const maxFolderDepth = 100

// fieldSanitizer removes the separator and line breaks from a value. The C#
// writer neither quotes nor escapes fields, so a raw CR or LF would split the
// row and shift every following value.
var fieldSanitizer = strings.NewReplacer(";", "", "\r", "", "\n", "")

// SaveFilter controls the primary credential columns and inheritance block.
// Secondary credential columns are always emitted, matching the C# format.
type SaveFilter struct {
	Username    bool
	Domain      bool
	Password    bool
	Inheritance bool
}

type SerializeOptions struct {
	SaveFilter *SaveFilter
}

type csvRecord struct {
	node     connection.Node
	parentID string
}

// Serialize writes target and its descendants in C# depth-first postorder.
// Only a true connection-tree root is omitted.
func Serialize(target connection.Node, options SerializeOptions) ([]byte, error) {
	if target == nil || target.Base() == nil {
		return nil, ErrInvalidTree
	}
	if err := validateSchema(); err != nil {
		return nil, err
	}
	filter := normalizeFilter(options.SaveFilter)
	active := activeColumns(filter)
	var out bytes.Buffer
	out.WriteString(strings.Join(publishedHeaders(active), ";"))
	// The C# inheritance append omits its final delimiter. The base header and
	// every data row retain one.
	if !filter.Inheritance {
		out.WriteByte(';')
	}
	if err := serializePostorder(&out, target, active, filter); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func serializePostorder(out *bytes.Buffer, node connection.Node, active []column, filter SaveFilter) error {
	if container, ok := node.(*connection.ContainerInfo); ok {
		for _, child := range container.Children() {
			if err := serializePostorder(out, child, active, filter); err != nil {
				return err
			}
		}
	}
	if container, ok := node.(*connection.ContainerInfo); ok && container.IsRoot() {
		return nil
	}
	values := node.Base().Effective()
	row := make([]string, len(active))
	for i, descriptor := range active {
		value, err := encodeColumn(node, values, descriptor)
		if err != nil {
			return fmt.Errorf("csv: encode node %q: %w", node.Base().ID(), err)
		}
		row[i] = value
	}
	out.WriteByte('\n')
	writeRow(out, row)
	return nil
}

func encodeColumn(node connection.Node, values connection.ConnectionValues, descriptor column) (string, error) {
	info := node.Base()
	if descriptor.source == columnMeta {
		switch descriptor.header {
		case "Name":
			return info.Raw.Name, nil
		case "Id":
			return info.ID(), nil
		case "Parent":
			if info.Parent() == nil {
				return "", nil
			}
			return info.Parent().ID(), nil
		case "NodeType":
			return string(node.Kind()), nil
		}
	}
	if descriptor.source == columnInheritance {
		return formatBool(reflect.ValueOf(info.Inheritance).FieldByName(descriptor.field).Bool()), nil
	}
	return formatValue(reflect.ValueOf(values).FieldByName(descriptor.field)), nil
}

func formatValue(value reflect.Value) string {
	switch value.Kind() {
	case reflect.String:
		return value.String()
	case reflect.Bool:
		return formatBool(value.Bool())
	case reflect.Int:
		return strconv.FormatInt(value.Int(), 10)
	default:
		return fmt.Sprint(value.Interface())
	}
}

func formatBool(value bool) string {
	if value {
		return "True"
	}
	return "False"
}

func writeRow(out *bytes.Buffer, fields []string) {
	for _, field := range fields {
		out.WriteString(fieldSanitizer.Replace(field))
		out.WriteByte(';')
	}
}

// Deserialize reconstructs an ordered tree. Published C# files use positional
// decoding to account for their defective header; other inputs are header-led.
// Unknown columns and malformed typed values are ignored as by the C# reader.
func Deserialize(data []byte) (*connection.ContainerInfo, error) {
	if err := validateSchema(); err != nil {
		return nil, err
	}
	// A UTF-8 BOM from a Windows editor breaks the first header name, which
	// would drop the name column and shift the merged-column tail.
	data = bytes.TrimPrefix(data, []byte("\ufeff"))
	lines, err := nonEmptyLines(data)
	if err != nil {
		return nil, err
	}
	records, byID, err := decodeRecords(lines)
	if err != nil {
		return nil, err
	}
	rootID := omittedRootID(records, byID)
	var root *connection.ContainerInfo
	if rootID == "" {
		root, err = connection.NewRootInfo()
	} else {
		root, err = connection.NewRootInfoWithID(rootID)
	}
	if err != nil {
		return nil, fmt.Errorf("csv: create root: %w", err)
	}
	if err := attachRecords(root, records, byID); err != nil {
		return nil, err
	}
	if err := validateDepth(root); err != nil {
		return nil, err
	}
	return root, nil
}

// decodeRecords decodes every data line and indexes the nodes by ID.
func decodeRecords(lines []inputLine) ([]csvRecord, map[string]connection.Node, error) {
	headings := splitLine(lines[0].text)
	descriptors, canonical := inputColumns(headings)
	records := make([]csvRecord, 0, len(lines)-1)
	byID := make(map[string]connection.Node, len(lines)-1)
	for _, line := range lines[1:] {
		fields := splitLine(line.text)
		if canonical {
			descriptors = canonicalRowColumns(headings)
		}
		rec, err := decodeRecord(fields, descriptors)
		if err != nil {
			return nil, nil, fmt.Errorf("csv: line %d: %w", line.number, err)
		}
		if _, duplicate := byID[rec.node.Base().ID()]; duplicate {
			// Dictionary.Add throws in C#; retain a typed structural error.
			return nil, nil, fmt.Errorf("%w: duplicate node ID %q", ErrMalformedRow, rec.node.Base().ID())
		}
		byID[rec.node.Base().ID()] = rec.node
		records = append(records, rec)
	}
	return records, byID, nil
}

// attachRecords links each node under its parent container, falling back to the
// root when the parent is missing, is not a container or refuses the child.
func attachRecords(root *connection.ContainerInfo, records []csvRecord, byID map[string]connection.Node) error {
	for _, rec := range records {
		parent := root
		if candidate, exists := byID[rec.parentID]; exists {
			if container, ok := candidate.(*connection.ContainerInfo); ok {
				parent = container
			}
		}
		if err := parent.AddChild(rec.node); err != nil && parent != root {
			if fallbackErr := root.AddChild(rec.node); fallbackErr != nil {
				return fmt.Errorf("%w: attach node %q: %v", ErrInvalidTree, rec.node.Base().ID(), fallbackErr)
			}
		}
	}
	return nil
}

// validateDepth rejects trees nested deeper than maxFolderDepth. The walk is
// iterative so a hostile file cannot exhaust the goroutine stack before the
// limit is enforced.
func validateDepth(root *connection.ContainerInfo) error {
	type entry struct {
		container *connection.ContainerInfo
		depth     int
	}
	stack := []entry{{container: root}}
	for len(stack) > 0 {
		current := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if current.depth > maxFolderDepth {
			return fmt.Errorf("%w: folder nesting exceeds %d levels", ErrInvalidTree, maxFolderDepth)
		}
		for _, child := range current.container.Children() {
			if container, ok := child.(*connection.ContainerInfo); ok {
				stack = append(stack, entry{container: container, depth: current.depth + 1})
			}
		}
	}
	return nil
}

type inputLine struct {
	number int
	text   string
}

func nonEmptyLines(data []byte) ([]inputLine, error) {
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)
	lines := make([]inputLine, 0)
	for number := 1; scanner.Scan(); number++ {
		text := strings.TrimSuffix(scanner.Text(), "\r")
		if strings.TrimSpace(text) != "" {
			lines = append(lines, inputLine{number: number, text: text})
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("csv: read document: %w", err)
	}
	if len(lines) == 0 {
		return nil, ErrEmptyDocument
	}
	return lines, nil
}

func splitLine(line string) []string {
	fields := strings.Split(line, ";")
	if len(fields) > 0 && fields[len(fields)-1] == "" {
		fields = fields[:len(fields)-1]
	}
	return fields
}

func inputColumns(headings []string) ([]column, bool) {
	for _, filter := range possibleFilters(headings) {
		active := activeColumns(filter)
		if slicesEqual(headings, publishedHeaders(active)) {
			return active, true
		}
	}
	return headerLedColumns(headings), false
}

// headerLedColumns maps each heading to its value column. The published merged
// header stands for two columns, so it expands to two descriptors and the
// values that follow it stay aligned.
func headerLedColumns(headings []string) []column {
	descriptors := make([]column, 0, len(headings)+1)
	for _, heading := range headings {
		if heading == mergedHeader {
			descriptors = append(descriptors,
				column{header: heading, source: columnValue, field: "RedirectDiskDrivesCustom"},
				column{header: "", source: columnValue, field: "RedirectPorts"},
			)
			continue
		}
		descriptors = append(descriptors, columnForHeading(heading))
	}
	return descriptors
}

func canonicalRowColumns(headings []string) []column {
	for _, filter := range possibleFilters(headings) {
		active := activeColumns(filter)
		if slicesEqual(headings, publishedHeaders(active)) {
			return active
		}
	}
	return nil
}

func possibleFilters(headings []string) []SaveFilter {
	has := func(want string) bool {
		for _, heading := range headings {
			if heading == want {
				return true
			}
		}
		return false
	}
	return []SaveFilter{{
		Username: has("Username"), Domain: has("Domain"), Password: has("Password"),
		Inheritance: has("InheritCacheBitmaps"),
	}}
}

func columnForHeading(heading string) column {
	aliases := map[string]column{
		"RedirectDiskDrivesCustom":    {header: heading, source: columnValue, field: "RedirectDiskDrivesCustom"},
		"RedirectPorts":               {header: heading, source: columnValue, field: "RedirectPorts"},
		"InheritUserViaAPI":           {header: heading, source: columnInheritance, field: "UserViaAPI"},
		"InheritRedirectAudioCapture": {header: heading, source: columnInheritance, field: "RedirectAudioCapture"},
		"InheritRdpVersion":           {header: heading, source: columnInheritance, field: "RDPVersion"},
	}
	if descriptor, ok := aliases[heading]; ok {
		return descriptor
	}
	for _, descriptor := range columns {
		if descriptor.header == heading {
			return descriptor
		}
	}
	return column{header: heading, source: 255}
}

func decodeRecord(fields []string, descriptors []column) (csvRecord, error) {
	meta := make(map[string]string)
	for i, descriptor := range descriptors {
		if i >= len(fields) {
			break
		}
		if descriptor.source == columnMeta {
			meta[descriptor.header] = fields[i]
		}
	}
	node, base, err := newRecordNode(meta)
	if err != nil {
		return csvRecord{}, err
	}
	if name, exists := meta["Name"]; exists {
		base.Raw.Name = name
	}
	portAssigned := false
	for i, descriptor := range descriptors {
		if i >= len(fields) || descriptor.source == columnMeta || descriptor.source > columnInheritance {
			continue
		}
		if descriptor.source == columnValue && descriptor.field == "Port" {
			portAssigned = true
		}
		target := reflect.ValueOf(&base.Raw).Elem()
		if descriptor.source == columnInheritance {
			target = reflect.ValueOf(&base.Inheritance).Elem()
		}
		assignField(target.FieldByName(descriptor.field), fields[i])
	}
	// Like the XML decoder, an absent Port column falls back to the default of
	// the resolved protocol instead of keeping the RDP default.
	if !portAssigned {
		base.Raw.Port = connection.DefaultPort(base.Raw.Protocol)
	}
	return csvRecord{node: node, parentID: meta["Parent"]}, nil
}

// newRecordNode creates the container or connection described by the metadata
// columns.
func newRecordNode(meta map[string]string) (connection.Node, *connection.ConnectionInfo, error) {
	id := meta["Id"]
	var node connection.Node
	var base *connection.ConnectionInfo
	var err error
	if strings.EqualFold(meta["NodeType"], "Container") {
		var container *connection.ContainerInfo
		if id == "" {
			container, err = connection.NewContainerInfo()
		} else {
			container, err = connection.NewContainerInfoWithID(id)
		}
		node = container
		if container != nil {
			base = container.Base()
		}
	} else {
		if id == "" {
			base, err = connection.NewConnectionInfo()
		} else {
			base, err = connection.NewConnectionInfoWithID(id)
		}
		node = base
	}
	if err != nil {
		return nil, nil, fmt.Errorf("%w: ID %q: %v", ErrMalformedRow, id, err)
	}
	return node, base, nil
}

func assignField(field reflect.Value, value string) {
	if !field.IsValid() {
		return
	}
	switch field.Kind() {
	case reflect.String:
		if field.Type().Name() != "string" {
			canonical, ok := canonicalEnum(field.Type().Name(), value)
			if !ok {
				return
			}
			value = canonical
		}
		field.SetString(value)
	case reflect.Bool:
		if parsed, err := strconv.ParseBool(value); err == nil {
			field.SetBool(parsed)
		}
	case reflect.Int:
		if parsed, err := strconv.Atoi(value); err == nil {
			field.SetInt(int64(parsed))
		}
	}
}

// enumValues lists the persisted spelling of every string enum. Parsing is
// case-insensitive, but the canonical spelling is what the model stores.
var enumValues = map[string][]string{
	"ConnectionFrameColor":       {"None", "Red", "Yellow", "Green", "Blue", "Purple"},
	"ProtocolType":               {"RDP", "VNC", "SSH1", "SSH2", "Telnet", "Rlogin", "RAW", "HTTP", "HTTPS", "PowerShell", "ARD", "Terminal", "WSL", "AnyDesk", "IntApp", "Serial"},
	"RDPVersion":                 {"Rdc6", "Rdc7", "Rdc8", "Rdc9", "Rdc10", "Rdc11", "Highest"},
	"AuthenticationLevel":        {"NoAuth", "AuthRequired", "WarnOnFailedAuth"},
	"RenderingEngine":            {"IE", "EdgeChromium"},
	"RDGatewayUsageMethod":       {"Never", "Always", "Detect"},
	"RDGatewayCredentialMode":    {"No", "Yes", "SmartCard", "ExternalCredentialProvider", "AccessToken"},
	"RDPResolution":              {"SmartSize", "FitToWindow", "Fullscreen"},
	"RDPColors":                  {"Colors256", "Colors15Bit", "Colors16Bit", "Colors24Bit", "Colors32Bit"},
	"RDPDiskDrives":              {"None", "Local", "All", "Custom"},
	"RDPSounds":                  {"BringToThisComputer", "LeaveAtRemoteComputer", "DoNotPlay"},
	"VNCCompression":             {"CompNone", "Comp0", "Comp1", "Comp2", "Comp3", "Comp4", "Comp5", "Comp6", "Comp7", "Comp8", "Comp9"},
	"VNCEncoding":                {"EncRaw", "EncRRE", "EncCorre", "EncHextile", "EncZlib", "EncTight", "EncZLibHex", "EncZRLE"},
	"VNCAuthMode":                {"AuthVNC", "AuthWin"},
	"VNCProxyType":               {"ProxyNone", "ProxyHTTP", "ProxySocks5", "ProxyUltra"},
	"VNCColors":                  {"ColNormal", "Col8Bit"},
	"VNCSmartSizeMode":           {"SmartSNo", "SmartSFree", "SmartSAspect"},
	"ExternalCredentialProvider": {"None", "DelineaSecretServer", "ClickstudiosPasswordState", "OnePassword", "VaultOpenbao"},
	"ExternalAddressProvider":    {"None", "AmazonWebServices"},
}

// canonicalEnum maps a case-insensitive CSV value to its stored spelling.
func canonicalEnum(typeName, value string) (string, bool) {
	for _, candidate := range enumValues[typeName] {
		if strings.EqualFold(value, candidate) {
			return candidate, true
		}
	}
	return "", false
}

func omittedRootID(records []csvRecord, byID map[string]connection.Node) string {
	rootID := ""
	for _, rec := range records {
		if rec.parentID == "" {
			continue
		}
		if _, exists := byID[rec.parentID]; exists {
			continue
		}
		if rootID == "" {
			rootID = rec.parentID
		} else if rootID != rec.parentID {
			return ""
		}
	}
	return rootID
}

func activeColumns(filter SaveFilter) []column {
	active := make([]column, 0, len(columns))
	for _, descriptor := range columns {
		if descriptor.source == columnInheritance && !filter.Inheritance {
			continue
		}
		if descriptor.filter != filterNone && !filterAllows(filter, descriptor.filter) {
			continue
		}
		active = append(active, descriptor)
	}
	return active
}

func publishedHeaders(descriptors []column) []string {
	headers := make([]string, 0, len(descriptors))
	for _, descriptor := range descriptors {
		if descriptor.header != "" {
			headers = append(headers, descriptor.header)
		}
	}
	return headers
}

func filterAllows(filter SaveFilter, kind filterKind) bool {
	switch kind {
	case filterUsername:
		return filter.Username
	case filterPassword:
		return filter.Password
	case filterDomain:
		return filter.Domain
	default:
		return true
	}
}

func normalizeFilter(filter *SaveFilter) SaveFilter {
	if filter == nil {
		return SaveFilter{Username: true, Domain: true, Password: true, Inheritance: true}
	}
	return *filter
}

func slicesEqual(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

func validateSchema() error {
	valuesType := reflect.TypeOf(connection.ConnectionValues{})
	inheritanceType := reflect.TypeOf(connection.InheritanceFlags{})
	emptyHeaders := 0
	for i, descriptor := range columns {
		if descriptor.source == columnMeta {
			if descriptor.header == "" {
				return fmt.Errorf("%w: metadata column %d has no header", ErrInvalidSchema, i)
			}
			continue
		}
		if descriptor.header == "" {
			emptyHeaders++
		}
		target := valuesType
		if descriptor.source == columnInheritance {
			target = inheritanceType
		}
		field, ok := target.FieldByName(descriptor.field)
		if !ok {
			return fmt.Errorf("%w: column %d references %s", ErrInvalidSchema, i, descriptor.field)
		}
		if descriptor.source == columnInheritance && field.Type.Kind() != reflect.Bool {
			return fmt.Errorf("%w: inheritance field %s is not bool", ErrInvalidSchema, descriptor.field)
		}
	}
	if emptyHeaders != 1 {
		return fmt.Errorf("%w: expected one merged-header value, got %d", ErrInvalidSchema, emptyHeaders)
	}
	return nil
}
