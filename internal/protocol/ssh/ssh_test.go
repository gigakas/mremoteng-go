package ssh

import (
	"bufio"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	cryptossh "golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"
)

// testServer is an in-process SSH server used to exercise the real client.
type testServer struct {
	address  string
	signer   cryptossh.Signer
	knownKey cryptossh.PublicKey
}

// testServerAuth overrides the server authentication callbacks; a nil field
// disables that method, which a nil PublicKeyCallback leaves unadvertised.
type testServerAuth struct {
	Password            func(cryptossh.ConnMetadata, []byte) (*cryptossh.Permissions, error)
	KeyboardInteractive func(cryptossh.ConnMetadata, cryptossh.KeyboardInteractiveChallenge) (*cryptossh.Permissions, error)
	PublicKey           func(cryptossh.ConnMetadata, cryptossh.PublicKey) (*cryptossh.Permissions, error)
}

func newTestServer(t *testing.T) *testServer {
	t.Helper()
	return newTestServerWith(t, testServerAuth{
		Password:            acceptTestPassword,
		KeyboardInteractive: acceptTestKeyboardInteractive,
	})
}

func newTestServerWith(t *testing.T, auth testServerAuth) *testServer {
	t.Helper()
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate host key: %v", err)
	}
	signer, err := cryptossh.NewSignerFromKey(privateKey)
	if err != nil {
		t.Fatalf("signer: %v", err)
	}
	config := &cryptossh.ServerConfig{
		PasswordCallback:            auth.Password,
		KeyboardInteractiveCallback: auth.KeyboardInteractive,
		PublicKeyCallback:           auth.PublicKey,
	}
	config.AddHostKey(signer)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })

	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go serveTestConn(conn, config)
		}
	}()
	return &testServer{address: listener.Addr().String(), signer: signer, knownKey: signer.PublicKey()}
}

func acceptTestPassword(_ cryptossh.ConnMetadata, password []byte) (*cryptossh.Permissions, error) {
	if string(password) == "correct-horse" {
		return nil, nil
	}
	return nil, fmt.Errorf("invalid password")
}

func acceptTestKeyboardInteractive(_ cryptossh.ConnMetadata, challenge cryptossh.KeyboardInteractiveChallenge) (*cryptossh.Permissions, error) {
	answers, err := challenge("", "", []string{"Password: "}, []bool{false})
	if err != nil {
		return nil, err
	}
	if len(answers) == 1 && answers[0] == "correct-horse" {
		return nil, nil
	}
	return nil, fmt.Errorf("invalid password")
}

func rejectTestPassword(_ cryptossh.ConnMetadata, _ []byte) (*cryptossh.Permissions, error) {
	return nil, fmt.Errorf("password authentication disabled")
}

func rejectTestKeyboardInteractive(_ cryptossh.ConnMetadata, _ cryptossh.KeyboardInteractiveChallenge) (*cryptossh.Permissions, error) {
	return nil, fmt.Errorf("keyboard-interactive authentication disabled")
}

func serveTestConn(conn net.Conn, config *cryptossh.ServerConfig) {
	defer func() { _ = conn.Close() }()
	serverConn, channels, requests, err := cryptossh.NewServerConn(conn, config)
	if err != nil {
		return
	}
	defer func() { _ = serverConn.Close() }()
	go cryptossh.DiscardRequests(requests)
	for newChannel := range channels {
		if newChannel.ChannelType() != "session" {
			_ = newChannel.Reject(cryptossh.UnknownChannelType, "unsupported")
			continue
		}
		channel, reqs, err := newChannel.Accept()
		if err != nil {
			continue
		}
		go serveSession(channel, reqs)
	}
}

// serveSession answers pty/shell requests and echoes input, which is enough to
// exercise the interactive client path.
func serveSession(channel cryptossh.Channel, requests <-chan *cryptossh.Request) {
	for request := range requests {
		switch request.Type {
		case "pty-req":
			_ = request.Reply(true, nil)
		case "shell":
			_ = request.Reply(true, nil)
			go func() {
				_, _ = io.Copy(channel, channel)
			}()
		case "window-change":
			_ = request.Reply(true, nil)
		default:
			_ = request.Reply(false, nil)
		}
	}
}

func (s *testServer) target(t *testing.T) Target {
	t.Helper()
	return targetFromAddress(t, s.address)
}

func targetFromAddress(t *testing.T, address string) Target {
	t.Helper()
	host, portText, err := net.SplitHostPort(address)
	if err != nil {
		t.Fatalf("split address: %v", err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatalf("parse port: %v", err)
	}
	return Target{Host: host, Port: port, Username: "tester"}
}

// writeKnownHostsFile writes one entry for address and returns the file path.
func writeKnownHostsFile(t *testing.T, address string, key cryptossh.PublicKey) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "known_hosts")
	line := knownhosts.Line([]string{knownhosts.Normalize(address)}, key)
	if err := os.WriteFile(path, []byte(line+"\n"), 0o600); err != nil {
		t.Fatalf("write known_hosts: %v", err)
	}
	return path
}

// writeTestKeyFile stores an unencrypted test key and returns its path and signer.
func writeTestKeyFile(t *testing.T) (string, cryptossh.Signer) {
	t.Helper()
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	signer, err := cryptossh.NewSignerFromKey(privateKey)
	if err != nil {
		t.Fatalf("signer: %v", err)
	}
	block, err := cryptossh.MarshalPrivateKey(privateKey, "test")
	if err != nil {
		t.Fatalf("marshal key: %v", err)
	}
	return writeKeyBlock(t, pem.EncodeToMemory(block)), signer
}

// writePassphraseKeyFile stores a passphrase-protected key and returns its path
// and the signer it would provide once decrypted.
func writePassphraseKeyFile(t *testing.T, passphrase string) (string, cryptossh.Signer) {
	t.Helper()
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	signer, err := cryptossh.NewSignerFromKey(privateKey)
	if err != nil {
		t.Fatalf("signer: %v", err)
	}
	block, err := cryptossh.MarshalPrivateKeyWithPassphrase(privateKey, "test", []byte(passphrase))
	if err != nil {
		t.Fatalf("marshal encrypted key: %v", err)
	}
	return writeKeyBlock(t, pem.EncodeToMemory(block)), signer
}

func writeKeyBlock(t *testing.T, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "id_test")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write key file: %v", err)
	}
	return path
}

// startTestAgent serves an in-process SSH agent on a unix socket. It holds one
// key unrelated to any test server, which is what a real agent often does.
func startTestAgent(t *testing.T) string {
	t.Helper()
	socket := filepath.Join(t.TempDir(), "agent.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatalf("listen on agent socket: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })

	keyring := agent.NewKeyring()
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate agent key: %v", err)
	}
	if err := keyring.Add(agent.AddedKey{PrivateKey: privateKey}); err != nil {
		t.Fatalf("add agent key: %v", err)
	}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = conn.Close() }()
				_ = agent.ServeAgent(keyring, conn)
			}()
		}
	}()
	return socket
}

// silentServer accepts connections and never speaks SSH, so only the client
// deadline can end the attempt.
func silentServer(t *testing.T) Target {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	var mu sync.Mutex
	var conns []net.Conn
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			conns = append(conns, conn)
			mu.Unlock()
			// Close eventually so a client without a deadline fails instead of
			// hanging the test binary forever.
			go func() {
				time.Sleep(2 * time.Second)
				_ = conn.Close()
			}()
		}
	}()
	t.Cleanup(func() {
		_ = listener.Close()
		mu.Lock()
		defer mu.Unlock()
		for _, conn := range conns {
			_ = conn.Close()
		}
	})
	return targetFromAddress(t, listener.Addr().String())
}

func TestProbe_TrustedHostAndPassword_Succeeds(t *testing.T) {
	server := newTestServer(t)
	target := server.target(t)
	knownHosts := writeKnownHostsFile(t, server.address, server.knownKey)

	result, err := Probe(target, Options{
		Password:        "correct-horse",
		KnownHostsFiles: []string{knownHosts},
		Timeout:         5 * time.Second,
	})
	if err != nil {
		t.Fatalf("Probe: %v", err)
	}
	if !result.HostKeyVerified {
		t.Error("HostKeyVerified = false, want true for a known host")
	}
	if want := cryptossh.FingerprintSHA256(server.knownKey); result.Fingerprint != want {
		t.Errorf("Fingerprint = %q, want %q", result.Fingerprint, want)
	}
	if result.ServerVersion == "" {
		t.Error("ServerVersion is empty")
	}
	if len(result.AuthMethods) == 0 || result.AuthMethods[len(result.AuthMethods)-1] != "password" {
		t.Errorf("AuthMethods = %v, want password last", result.AuthMethods)
	}
}

func TestProbe_UnknownHost_ReportsFingerprint(t *testing.T) {
	server := newTestServer(t)
	_, err := Probe(server.target(t), Options{
		Password:        "correct-horse",
		KnownHostsFiles: []string{filepath.Join(t.TempDir(), "absent_known_hosts")},
		Timeout:         5 * time.Second,
	})
	var unknown *UnknownHostKeyError
	if !errors.As(err, &unknown) {
		t.Fatalf("Probe error = %v, want UnknownHostKeyError", err)
	}
	if want := cryptossh.FingerprintSHA256(server.knownKey); unknown.Fingerprint != want {
		t.Errorf("Fingerprint = %q, want %q", unknown.Fingerprint, want)
	}
}

func TestProbe_AcceptAnyHostKey_SucceedsButUnverified(t *testing.T) {
	server := newTestServer(t)
	result, err := Probe(server.target(t), Options{
		Password:         "correct-horse",
		AcceptAnyHostKey: true,
		Timeout:          5 * time.Second,
	})
	if err != nil {
		t.Fatalf("Probe: %v", err)
	}
	if result.HostKeyVerified {
		t.Error("HostKeyVerified = true after accepting any key")
	}
}

func TestProbe_TrustedFingerprint_AcceptsUnknownHost(t *testing.T) {
	server := newTestServer(t)
	result, err := Probe(server.target(t), Options{
		Password:           "correct-horse",
		KnownHostsFiles:    []string{filepath.Join(t.TempDir(), "absent_known_hosts")},
		TrustedFingerprint: cryptossh.FingerprintSHA256(server.knownKey),
		Timeout:            5 * time.Second,
	})
	if err != nil {
		t.Fatalf("Probe with the approved fingerprint: %v", err)
	}
	if !result.HostKeyVerified {
		t.Error("HostKeyVerified = false, want true for a fingerprint-pinned host")
	}
}

func TestProbe_TrustedFingerprintMismatch_RejectsUnknownHost(t *testing.T) {
	server := newTestServer(t)
	other := newTestServer(t)
	_, err := Probe(server.target(t), Options{
		Password:           "correct-horse",
		KnownHostsFiles:    []string{filepath.Join(t.TempDir(), "absent_known_hosts")},
		TrustedFingerprint: cryptossh.FingerprintSHA256(other.knownKey),
		Timeout:            5 * time.Second,
	})
	var unknown *UnknownHostKeyError
	if !errors.As(err, &unknown) {
		t.Fatalf("Probe error = %v, want UnknownHostKeyError", err)
	}
	if want := cryptossh.FingerprintSHA256(server.knownKey); unknown.Fingerprint != want {
		t.Errorf("Fingerprint = %q, want the rejected key %q", unknown.Fingerprint, want)
	}
}

func TestProbe_KnownHostsMismatch_StillFailsWithTrustedFingerprint(t *testing.T) {
	server := newTestServer(t)
	other := newTestServer(t)
	knownHosts := writeKnownHostsFile(t, server.address, other.knownKey)
	_, err := Probe(server.target(t), Options{
		Password:           "correct-horse",
		KnownHostsFiles:    []string{knownHosts},
		TrustedFingerprint: cryptossh.FingerprintSHA256(server.knownKey),
		Timeout:            5 * time.Second,
	})
	if err == nil {
		t.Fatal("Probe accepted a key that contradicts known_hosts")
	}
	var unknown *UnknownHostKeyError
	if errors.As(err, &unknown) {
		t.Fatalf("Probe error = %v, want a known_hosts mismatch", err)
	}
}

func TestProbe_AgentWithUnrelatedKey_StillOffersKeyFile(t *testing.T) {
	keyPath, keySigner := writeTestKeyFile(t)
	accepted := keySigner.PublicKey().Marshal()
	server := newTestServerWith(t, testServerAuth{
		PublicKey: func(_ cryptossh.ConnMetadata, key cryptossh.PublicKey) (*cryptossh.Permissions, error) {
			if bytes.Equal(key.Marshal(), accepted) {
				return nil, nil
			}
			return nil, fmt.Errorf("unexpected key %s", key.Type())
		},
	})
	t.Setenv("SSH_AUTH_SOCK", startTestAgent(t))

	result, err := Probe(server.target(t), Options{
		KeyPaths:         []string{keyPath},
		AcceptAnyHostKey: true,
		Timeout:          5 * time.Second,
	})
	if err != nil {
		t.Fatalf("Probe: %v (agent signers must not consume the only publickey attempt)", err)
	}
	wantName := filepath.Base(keyPath)
	if !containsString(result.AuthMethods, wantName) {
		t.Errorf("AuthMethods = %v, want %q", result.AuthMethods, wantName)
	}
}

func TestProbe_KeyboardInteractiveWithoutPasswordMethod_Succeeds(t *testing.T) {
	server := newTestServerWith(t, testServerAuth{KeyboardInteractive: acceptTestKeyboardInteractive})
	result, err := Probe(server.target(t), Options{
		Password:         "correct-horse",
		AcceptAnyHostKey: true,
		Timeout:          5 * time.Second,
	})
	if err != nil {
		t.Fatalf("Probe: %v", err)
	}
	if !containsString(result.AuthMethods, "keyboard-interactive") {
		t.Errorf("AuthMethods = %v, want keyboard-interactive", result.AuthMethods)
	}
}

func TestKeyboardInteractiveChallenge_SingleHiddenPrompt_AnswersPassword(t *testing.T) {
	challenge := keyboardInteractiveChallenge("secret")
	answers, err := challenge("", "", []string{"Password: "}, []bool{false})
	if err != nil {
		t.Fatalf("challenge: %v", err)
	}
	if len(answers) != 1 || answers[0] != "secret" {
		t.Fatalf("answers = %v, want [secret]", answers)
	}
}

func TestKeyboardInteractiveChallenge_UnsupportedPrompts_AnswersNothing(t *testing.T) {
	cases := map[string]struct {
		questions []string
		echos     []bool
	}{
		"two prompts":    {questions: []string{"Password: ", "Token: "}, echos: []bool{false, false}},
		"visible prompt": {questions: []string{"Username: "}, echos: []bool{true}},
		"no prompt":      {},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			answers, err := keyboardInteractiveChallenge("secret")("", "", tc.questions, tc.echos)
			if err != nil || len(answers) != 0 {
				t.Fatalf("challenge = %v, %v; want no answers and no error", answers, err)
			}
		})
	}
}

func TestProbe_PassphraseProtectedKey_ReportsSkippedKey(t *testing.T) {
	keyPath, _ := writePassphraseKeyFile(t, "different-passphrase")
	server := newTestServer(t)
	_, err := Probe(server.target(t), Options{
		KeyPaths:         []string{keyPath},
		Password:         "wrong",
		AcceptAnyHostKey: true,
		Timeout:          5 * time.Second,
	})
	if err == nil {
		t.Fatal("Probe succeeded with a wrong password and a locked key")
	}
	if !strings.Contains(err.Error(), filepath.Base(keyPath)) {
		t.Fatalf("error %q does not name the skipped key %q", err, filepath.Base(keyPath))
	}
}

func TestProbe_PasswordIsNotUsedAsKeyPassphrase(t *testing.T) {
	const secret = "correct-horse"
	keyPath, keySigner := writePassphraseKeyFile(t, secret)
	accepted := keySigner.PublicKey().Marshal()
	server := newTestServerWith(t, testServerAuth{
		PublicKey: func(_ cryptossh.ConnMetadata, key cryptossh.PublicKey) (*cryptossh.Permissions, error) {
			if bytes.Equal(key.Marshal(), accepted) {
				return nil, nil
			}
			return nil, fmt.Errorf("unexpected key %s", key.Type())
		},
		Password:            rejectTestPassword,
		KeyboardInteractive: rejectTestKeyboardInteractive,
	})
	_, err := Probe(server.target(t), Options{
		KeyPaths:         []string{keyPath},
		Password:         secret,
		AcceptAnyHostKey: true,
		Timeout:          5 * time.Second,
	})
	if err == nil {
		t.Fatal("authentication used the password as a key passphrase")
	}
	if !strings.Contains(err.Error(), filepath.Base(keyPath)) {
		t.Fatalf("error %q does not name the skipped key %q", err, filepath.Base(keyPath))
	}
}

func TestProbe_SilentServer_HandshakeHonoursTimeout(t *testing.T) {
	timeout := 300 * time.Millisecond
	start := time.Now()
	_, err := Probe(silentServer(t), Options{
		Password:         "secret",
		AcceptAnyHostKey: true,
		Timeout:          timeout,
	})
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("Probe succeeded against a server that never sends a version")
	}
	if elapsed > 1500*time.Millisecond {
		t.Fatalf("Probe took %v with Timeout %v; the handshake is not bounded", elapsed, timeout)
	}
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func TestProbe_WrongPassword_ReturnsAuthenticationError(t *testing.T) {
	server := newTestServer(t)
	_, err := Probe(server.target(t), Options{
		Password:         "wrong",
		AcceptAnyHostKey: true,
		Timeout:          5 * time.Second,
	})
	if err == nil {
		t.Fatal("Probe succeeded with a wrong password")
	}
	var unknown *UnknownHostKeyError
	if errors.As(err, &unknown) {
		t.Fatalf("error = %v, want an authentication failure", err)
	}
}

func TestProbe_NoCredentials_ReturnsErrNoAuthMethod(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "")
	home := t.TempDir()
	t.Setenv("HOME", home)
	_, err := Probe(Target{Host: "127.0.0.1", Port: 1, Username: "nobody"}, Options{Timeout: time.Second})
	if !errors.Is(err, ErrNoAuthMethod) {
		t.Fatalf("Probe error = %v, want ErrNoAuthMethod", err)
	}
}

func TestOpenShell_ShortTimeout_KeepsEstablishedSession(t *testing.T) {
	server := newTestServer(t)
	shell, _, err := OpenShell(server.target(t), Options{
		Password:         "correct-horse",
		AcceptAnyHostKey: true,
		Timeout:          250 * time.Millisecond,
	}, TermSize{})
	if err != nil {
		t.Fatalf("OpenShell: %v", err)
	}
	defer func() { _ = shell.Close() }()

	time.Sleep(600 * time.Millisecond) // longer than the handshake timeout
	if err := shell.Input([]byte("still-alive\r")); err != nil {
		t.Fatalf("Input after the timeout window: %v", err)
	}
	line := make(chan string, 1)
	errs := make(chan error, 1)
	go func() {
		text, err := bufio.NewReader(shell.Output()).ReadString('\r')
		if err != nil {
			errs <- err
			return
		}
		line <- text
	}()
	select {
	case text := <-line:
		if text != "still-alive\r" {
			t.Fatalf("echo = %q, want %q", text, "still-alive\r")
		}
	case err := <-errs:
		t.Fatalf("read echo: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for the established session")
	}
}

func TestOpenShell_PTYAndEcho_TransfersInputAndOutput(t *testing.T) {
	server := newTestServer(t)
	shell, result, err := OpenShell(server.target(t), Options{
		Password:         "correct-horse",
		AcceptAnyHostKey: true,
		Timeout:          5 * time.Second,
	}, TermSize{Cols: 100, Rows: 30})
	if err != nil {
		t.Fatalf("OpenShell: %v", err)
	}
	defer func() {
		if err := shell.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	}()
	if result.Fingerprint == "" {
		t.Error("result fingerprint is empty")
	}
	if err := shell.Input([]byte("hello\r")); err != nil {
		t.Fatalf("Input: %v", err)
	}
	reader := bufio.NewReader(shell.Output())
	line, err := reader.ReadString('\r')
	if err != nil {
		t.Fatalf("read echoed output: %v", err)
	}
	if line != "hello\r" {
		t.Fatalf("echo = %q, want %q", line, "hello\r")
	}
	if err := shell.Resize(TermSize{Cols: 120, Rows: 40}); err != nil {
		t.Fatalf("Resize: %v", err)
	}
}

// TestProbeAndShell_LocalContainer exercises a real SSH server, for example the
// container started with:
//
//	docker run -d --name ssh-test -p 12222:2222 -e USER_NAME=demo \
//	  -e USER_PASSWORD=demo -e PASSWORD_ACCESS=true \
//	  lscr.io/linuxserver/openssh-server:latest
//	SSH_LOCAL=127.0.0.1:12222 SSH_LOCAL_USER=demo SSH_LOCAL_PASSWORD=demo \
//	  go test ./internal/protocol/ssh/ -run LocalContainer -v
func TestProbeAndShell_LocalContainer(t *testing.T) {
	endpoint := os.Getenv("SSH_LOCAL")
	if endpoint == "" {
		t.Skip("SSH_LOCAL not set; no local SSH container to probe")
	}
	host, portText, err := net.SplitHostPort(endpoint)
	if err != nil {
		t.Fatalf("SSH_LOCAL: %v", err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatalf("SSH_LOCAL port: %v", err)
	}
	target := Target{Host: host, Port: port, Username: os.Getenv("SSH_LOCAL_USER")}
	options := Options{
		Password:         os.Getenv("SSH_LOCAL_PASSWORD"),
		AcceptAnyHostKey: true,
		Timeout:          15 * time.Second,
	}

	result, err := Probe(target, options)
	if err != nil {
		t.Fatalf("Probe: %v", err)
	}
	if result.ServerVersion == "" || result.Fingerprint == "" {
		t.Errorf("incomplete result: %+v", result)
	}

	shell, _, err := OpenShell(target, options, TermSize{Cols: 100, Rows: 30})
	if err != nil {
		t.Fatalf("OpenShell: %v", err)
	}
	defer func() { _ = shell.Close() }()
	if err := shell.Input([]byte("echo container-ok\n")); err != nil {
		t.Fatalf("Input: %v", err)
	}
	reader := bufio.NewReader(shell.Output())
	deadline := time.Now().Add(20 * time.Second)
	collected := ""
	for time.Now().Before(deadline) {
		line, err := reader.ReadString('\n')
		collected += line
		if strings.Contains(collected, "container-ok") {
			t.Logf("shell responded; server %s", result.ServerVersion)
			return
		}
		if err != nil {
			break
		}
	}
	t.Fatalf("shell did not echo container-ok; output: %q", collected)
}

func TestOpenShell_UnreachableHost_ReturnsError(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "")
	_, _, err := OpenShell(Target{Host: "127.0.0.1", Port: 1, Username: "tester"}, Options{
		Password:         "secret",
		AcceptAnyHostKey: true,
		Timeout:          500 * time.Millisecond,
	}, TermSize{})
	if err == nil {
		t.Fatal("OpenShell succeeded against a closed port")
	}
}

func TestProbe_UnreachableHost_ReturnsConnectError(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "")
	_, err := Probe(Target{Host: "127.0.0.1", Port: 1, Username: "tester"}, Options{
		Password:         "secret",
		AcceptAnyHostKey: true,
		Timeout:          500 * time.Millisecond,
	})
	if err == nil {
		t.Fatal("Probe succeeded against a closed port")
	}
}
