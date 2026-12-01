---
timestamp: 2026-12-01T22:33:21Z
agent: claude-code
files:
  - internal/protocol/ssh/files.go
  - internal/protocol/ssh/keepalive_test.go
  - internal/ui/remote_files.go
  - internal/ui/remote_files_test.go
---

Show elapsed time while an SFTP checksum is verified

While the server hashes its copy nothing comes back, and the static Verifying message looked like a frozen window. The status line now counts the elapsed seconds once a second and says that Stop cancels.
