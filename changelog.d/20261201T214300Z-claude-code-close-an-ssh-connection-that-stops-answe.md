---
timestamp: 2026-12-01T21:43:00Z
agent: claude-code
files:
  - internal/protocol/ssh/files.go
  - internal/protocol/ssh/keepalive_test.go
  - internal/protocol/ssh/ratelimit.go
  - internal/protocol/ssh/ratelimit_test.go
  - internal/protocol/ssh/ssh.go
  - internal/protocol/ssh/transfer_concurrency_test.go
  - internal/protocol/ssh/verify.go
  - internal/protocol/ssh/verify_test.go
  - internal/ui/remote_files.go
  - internal/ui/remote_files_test.go
---

Close an SSH connection that stops answering keepalives

Keepalive probes now run every 15 s with a 15 s reply timeout and the connection is closed after three misses, so a transfer on a stalled flow fails with an error in about 45 s instead of hanging until TCP gives up.
