---
timestamp: 2026-12-01T21:46:51Z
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
  - internal/ui/filepane.go
  - internal/ui/filepane_test.go
  - internal/ui/remote_files.go
  - internal/ui/remote_files_test.go
---

List remote directories off the UI thread

The remote file pane listed the SFTP host on the UI thread, so after a transfer was cancelled or failed on a stalled connection the refresh blocked forever and froze the whole window. Remote listings now run in a goroutine and only the latest answer updates the pane.
