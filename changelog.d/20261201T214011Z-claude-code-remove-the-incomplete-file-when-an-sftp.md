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

Remove the incomplete file when an SFTP copy fails or is cancelled

A failed or cancelled upload or download now deletes the half-written destination file and says so in the error, so an incomplete file is never mistaken for a good one.
