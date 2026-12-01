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

Add a bandwidth limit to SFTP transfers

The transfer window gains a Limit KiB/s field (0 means none). The limit is carried by the transfer context and shared by every file of one transfer, so a big upload no longer starves the terminal sessions on a slow uplink.
