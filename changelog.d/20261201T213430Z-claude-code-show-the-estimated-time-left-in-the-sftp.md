---
timestamp: 2026-12-01T21:34:30Z
agent: claude-code
files:
  - internal/ui/remote_files.go
  - internal/ui/remote_files_test.go
---

Show the estimated time left in the SFTP progress line

The transfer status line now appends the time remaining, computed from the smoothed transfer rate and the bytes left, for example '9 min left'. It stays hidden until a rate and a total are known.
