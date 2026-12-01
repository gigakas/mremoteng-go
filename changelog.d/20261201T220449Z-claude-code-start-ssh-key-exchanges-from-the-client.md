---
timestamp: 2026-12-01T22:04:49Z
agent: claude-code
files:
  - internal/protocol/ssh/keepalive_test.go
  - internal/protocol/ssh/ssh.go
  - internal/ui/remote_files.go
  - internal/ui/remote_files_test.go
---

Start SSH key exchanges from the client every 256 MiB

Large SFTP downloads stalled near 1 GiB, where the server starts a rekey, while uploads (client-started rekey) completed. The client now rekeys every 256 MiB so the exchange always starts on its side.
