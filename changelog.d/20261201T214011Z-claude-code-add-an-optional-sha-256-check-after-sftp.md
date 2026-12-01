---
timestamp: 2026-12-01T21:40:11Z
agent: claude-code
files:
  - internal/protocol/ssh/files.go
  - internal/protocol/ssh/ratelimit.go
  - internal/protocol/ssh/ratelimit_test.go
  - internal/protocol/ssh/ssh.go
  - internal/protocol/ssh/transfer_concurrency_test.go
  - internal/protocol/ssh/verify.go
  - internal/protocol/ssh/verify_test.go
  - internal/ui/remote_files.go
  - internal/ui/remote_files_test.go
---

Add an optional SHA-256 check after SFTP transfers

The transfer window gains a Verify SHA-256 checkbox. After each copy the local file is hashed and compared with sha256sum run on the server, so nothing is read back over the network; a mismatch fails the transfer and a server without sha256sum only logs a warning.
