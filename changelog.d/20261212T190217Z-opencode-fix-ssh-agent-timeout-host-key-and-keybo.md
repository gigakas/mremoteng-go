---
timestamp: 2026-12-12T19:02:17Z
agent: opencode
files:
  - internal/protocol/ssh/ssh.go
  - internal/protocol/ssh/ssh_test.go
---

Fix SSH agent, timeout, host-key and keyboard-interactive authentication

Merge agent and key-file signers into one publickey method so an unrelated agent key no longer stops the key files (finding 4); bound the TCP dial and SSH handshake with Options.Timeout and clear the deadline after authentication so established sessions survive (finding 6); add Options.TrustedFingerprint so an unknown host is accepted only for the approved SHA-256 key while a contradicting known_hosts entry still fails (finding 10, API part); answer one hidden keyboard-interactive prompt with Options.Password and report passphrase-protected key files in the authentication error instead of dropping them silently or trying the password as their passphrase (finding 14).
