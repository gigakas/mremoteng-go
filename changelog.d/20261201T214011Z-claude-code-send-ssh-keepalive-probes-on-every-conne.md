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

Send SSH keepalive probes on every connection

Idle SSH connections are probed every 30 seconds with keepalive@openssh.com, which keeps NAT and firewall entries alive and closes a dead connection instead of leaving it hanging.
