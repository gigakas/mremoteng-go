// Package rdp launches FreeRDP as an external process. RDP is never linked into
// the application: the client binary is a runtime dependency, credentials reach
// it through stdin (never through argv) and the session window is embedded with
// FreeRDP's /parent-window instead of ad-hoc reparenting.
package rdp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Target is the RDP endpoint.
type Target struct {
	Host     string
	Port     int
	Username string
	Domain   string
}

// Options controls one launch. Nothing here is persisted.
type Options struct {
	// Password is written to FreeRDP's stdin via /from-stdin.
	Password string
	// ParentWindowID embeds the session in that X11 window; zero opens a
	// separate top-level window.
	ParentWindowID uint64
	// Executable overrides discovery (useful for tests).
	Executable string
	// AuthOnly verifies credentials and exits instead of opening a session.
	AuthOnly bool
	// IgnoreCertificate passes /cert:ignore. It is required when a server
	// presents a changed or self-signed certificate and must stay an explicit
	// user choice.
	IgnoreCertificate bool
	// Security selects the RDP security mode ("negotiate", "tls", "rdp"...).
	// Empty keeps the client default. "rdp" is legacy and only for servers
	// without TLS, so the UI asks for it explicitly.
	Security string
	// Width and Height request a session size when not embedded.
	Width  int
	Height int

	// Clipboard, Printers and Audio forward those devices to the session.
	Clipboard bool
	Printers  bool
	Audio     bool
	// Drives are shared as "name:path" entries.
	Drives []string
	// DynamicResolution lets the server drive the resolution. It breaks some
	// servers (xrdp), so it is an explicit choice.
	DynamicResolution bool
	// MultiMonitor spans every local monitor; only meaningful when not embedded.
	MultiMonitor bool
	// Gateway routes the session through an RD Gateway. The gateway password is
	// not sent: FreeRDP prompts for it.
	Gateway Gateway
}

// Gateway describes an RD Gateway hop. FreeRDP takes the whole hop as one
// argument, /gateway:g:<host>[:<port>],usage-method:direct|detect.
//
// The gateway credentials are deliberately absent. The installed client (FreeRDP
// 3.32) rejects a gateway user or domain unless a gateway password follows it, and
// this application never puts a password in an argument list, because argv is
// readable by every process of the machine. FreeRDP asks for the gateway
// credentials itself when the gateway requires them.
type Gateway struct {
	// Host is the gateway name or address.
	Host string
	// Port is the gateway HTTPS port; zero means 443.
	Port int
	// UsageMethod is "direct" (always use the gateway), "detect" (let the client
	// ask the server) or empty for the client default.
	UsageMethod string
}

// defaultGatewayPort is the RD Gateway HTTPS port.
const defaultGatewayPort = 443

// Problem reports why a configured gateway cannot be used. A gateway that is not
// configured has no problem.
func (g Gateway) Problem() error {
	host := strings.TrimSpace(g.Host)
	if host == "" {
		return nil
	}
	if strings.ContainsAny(host, " ,:/\t") {
		return fmt.Errorf("rdp: the gateway host %q cannot contain a comma, a colon or a space", host)
	}
	if g.Port < 0 || g.Port > 65535 {
		return fmt.Errorf("rdp: the gateway port %d is outside 1-65535", g.Port)
	}
	if method := strings.TrimSpace(g.UsageMethod); method != "" && gatewayUsageMethod(method) == "" {
		return fmt.Errorf("rdp: %q is not a gateway usage method (direct or detect)", method)
	}
	return nil
}

// gatewayArgument renders the single /gateway: argument, or "" when no gateway is
// configured. The combined form is the only one the installed client accepts:
// /g:, /gu: and /gd: are rejected as unknown options.
func gatewayArgument(g Gateway) string {
	if g.Problem() != nil || strings.TrimSpace(g.Host) == "" {
		return ""
	}
	port := g.Port
	if port == 0 {
		port = defaultGatewayPort
	}
	argument := fmt.Sprintf("/gateway:g:%s:%d", strings.TrimSpace(g.Host), port)
	if method := gatewayUsageMethod(g.UsageMethod); method != "" {
		argument += ",usage-method:" + method
	}
	return argument
}

// gatewayUsageMethod keeps only the values FreeRDP documents; anything else would
// make the client reject the whole command line.
func gatewayUsageMethod(method string) string {
	switch normalised := strings.ToLower(strings.TrimSpace(method)); normalised {
	case "direct", "detect":
		return normalised
	}
	return ""
}

// ErrClientMissing means no FreeRDP binary was found.
var ErrClientMissing = errors.New("rdp: no FreeRDP client found (xfreerdp3, xfreerdp)")

// candidateExecutables is ordered from newest to oldest client.
var candidateExecutables = []string{"xfreerdp3", "xfreerdp", "wlfreerdp"}

// FindExecutable returns the FreeRDP client to use.
func FindExecutable() (string, error) {
	for _, name := range candidateExecutables {
		if path, err := exec.LookPath(name); err == nil {
			return path, nil
		}
	}
	return "", ErrClientMissing
}

// Session is a running FreeRDP process.
type Session struct {
	cmd  *exec.Cmd
	done chan struct{}
	err  error

	mu      sync.Mutex
	output  bytes.Buffer
	started time.Time
}

// Launch starts FreeRDP. The caller owns the process and must Close it.
func Launch(target Target, options Options) (*Session, error) {
	executable := options.Executable
	if executable == "" {
		found, err := FindExecutable()
		if err != nil {
			return nil, err
		}
		executable = found
	}
	args := Arguments(target, options)
	cmd := exec.Command(executable, args...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("rdp: stdin pipe: %w", err)
	}
	session := &Session{cmd: cmd, done: make(chan struct{}), started: time.Now()}
	// A writer rather than a pipe: Wait returns only once all output arrived.
	cmd.Stdout, cmd.Stderr = session, session
	cmd.WaitDelay = drainDelay
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("rdp: start %s: %w", executable, err)
	}
	go func() {
		// Credentials are sent once; FreeRDP prompts on its own if it needs more.
		_, _ = io.WriteString(stdin, options.Password+"\n")
		_ = stdin.Close()
		session.err = cmd.Wait()
		close(session.done)
	}()
	return session, nil
}

// outputLimit is how much of the client output is kept for diagnostics.
const outputLimit = 8 * 1024

// drainDelay bounds the wait for output after the process exited, in case
// something it started still holds the pipe open.
const drainDelay = 2 * time.Second

// Write appends process output, keeping the last outputLimit bytes.
func (s *Session) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.output.Write(p)
	if excess := s.output.Len() - outputLimit; excess > 0 {
		s.output.Next(excess)
	}
	return len(p), nil
}

// Output returns the captured client output.
func (s *Session) Output() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.output.String()
}

// Uptime reports how long the client has been running.
func (s *Session) Uptime() time.Duration {
	if s == nil {
		return 0
	}
	return time.Since(s.started)
}

// Wait blocks until the session ends and reports its error.
func (s *Session) Wait() error {
	<-s.done
	return s.err
}

// Close terminates the session if it is still running.
func (s *Session) Close() error {
	select {
	case <-s.done:
		return nil
	default:
	}
	if s.cmd.Process != nil {
		return s.cmd.Process.Kill()
	}
	return nil
}

// PID reports the process identifier, or zero when the process already exited.
func (s *Session) PID() int {
	if s == nil || s.cmd.Process == nil {
		return 0
	}
	return s.cmd.Process.Pid
}

// Arguments builds the FreeRDP command line. Tests rely on this being free of
// secrets: the password never appears here.
func Arguments(target Target, options Options) []string {
	args := targetArguments(target)
	args = append(args, securityArguments(options)...)
	args = append(args, redirectionArguments(options)...)
	return append(args, displayArguments(options)...)
}

// targetArguments names the host and the account, and asks for the password on
// stdin.
func targetArguments(target Target) []string {
	port := target.Port
	if port == 0 {
		port = 3389
	}
	args := []string{fmt.Sprintf("/v:%s:%d", target.Host, port)}
	if target.Username != "" {
		args = append(args, "/u:"+target.Username)
	}
	if target.Domain != "" {
		args = append(args, "/d:"+target.Domain)
	}
	return append(args, "/from-stdin:force")
}

// securityArguments covers certificate handling and the security protocol.
func securityArguments(options Options) []string {
	var args []string
	if options.IgnoreCertificate {
		args = append(args, "/cert:ignore")
	} else {
		args = append(args, "/cert:tofu")
	}
	if options.Security != "" {
		args = append(args, "/sec:"+options.Security)
	}
	if options.AuthOnly {
		args = append(args, "+auth-only")
	}
	return args
}

// redirectionArguments covers clipboard, printers, audio and drives.
func redirectionArguments(options Options) []string {
	var args []string
	if options.Clipboard {
		args = append(args, "+clipboard")
	}
	if options.Printers {
		args = append(args, "/printer")
	}
	if options.Audio {
		args = append(args, "/sound", "/audio-mode:0")
	}
	for _, drive := range options.Drives {
		drive = strings.TrimSpace(drive)
		if drive == "" {
			continue
		}
		args = append(args, "/drive:"+drive)
	}
	return args
}

// displayArguments covers resolution, monitors, the gateway and embedding.
func displayArguments(options Options) []string {
	var args []string
	if options.DynamicResolution {
		args = append(args, "/dynamic-resolution")
	}
	if options.MultiMonitor {
		args = append(args, "/multimon")
	}
	if gateway := gatewayArgument(options.Gateway); gateway != "" {
		args = append(args, gateway)
	}
	if options.ParentWindowID != 0 {
		args = append(args, fmt.Sprintf("/parent-window:%d", options.ParentWindowID), "+smart-sizing")
	} else if options.Width > 0 && options.Height > 0 {
		args = append(args, fmt.Sprintf("/size:%dx%d", options.Width, options.Height))
	}
	return args
}

// CommandLine renders the argument list for logs and error messages. It never
// contains the password because credentials travel through stdin.
func CommandLine(args []string) string {
	return strings.Join(args, " ")
}

// Summarize reduces FreeRDP output to one bounded, actionable line: the first
// message mentioning a cause, otherwise the first non-empty line.
func Summarize(output string) string {
	interesting := []string{"Message:", "certificate", "ERRCONNECT", "Authentication", "password", "refused"}
	for _, line := range strings.Split(output, "\n") {
		cleaned := strings.TrimSpace(stripLogPrefixes(line))
		if cleaned == "" {
			continue
		}
		for _, marker := range interesting {
			if strings.Contains(cleaned, marker) {
				return clip(cleaned)
			}
		}
	}
	for _, line := range strings.Split(output, "\n") {
		if cleaned := strings.TrimSpace(stripLogPrefixes(line)); cleaned != "" {
			return clip(cleaned)
		}
	}
	return "no diagnostic output"
}

// stripLogPrefixes removes FreeRDP's timestamp and logger prefixes.
func stripLogPrefixes(line string) string {
	line = strings.TrimSpace(line)
	for strings.HasPrefix(line, "[") {
		end := strings.Index(line, "]")
		if end < 0 {
			break
		}
		line = strings.TrimSpace(line[end+1:])
	}
	// FreeRDP separates the logger prefix from the message with "- ", which reads
	// like a dash in the middle of a sentence once the prefix is gone.
	for _, separator := range []string{"- ", "@ "} {
		if strings.HasPrefix(line, separator) {
			line = strings.TrimSpace(line[len(separator):])
		}
	}
	return line
}

// clip bounds a message to a readable length.
func clip(text string) string {
	const limit = 240
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	runes := []rune(text)
	return string(runes[:limit]) + " …"
}

// AuthTimeout is the default bound for an auth-only probe.
const AuthTimeout = 20 * time.Second

// Probe verifies host reachability and credentials with FreeRDP's auth-only
// mode, which exits without opening a desktop. The returned text is FreeRDP's
// combined output, useful for diagnostics.
func Probe(target Target, options Options) (string, error) {
	executable := options.Executable
	if executable == "" {
		found, err := FindExecutable()
		if err != nil {
			return "", err
		}
		executable = found
	}
	options.AuthOnly = true
	ctx, cancel := context.WithTimeout(context.Background(), AuthTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, executable, Arguments(target, options)...)
	cmd.Stdin = strings.NewReader(options.Password + "\n")
	output, err := cmd.CombinedOutput()
	text := string(output)
	if ctx.Err() == context.DeadlineExceeded {
		return text, errors.New("rdp: authentication timed out")
	}
	if err != nil {
		return text, fmt.Errorf("rdp: authentication failed: %w: %s", err, Summarize(text))
	}
	return text, nil
}
