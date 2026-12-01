---
timestamp: 2026-12-01T20:24:54Z
agent: claude-code
files:
  - internal/ui/remote_files.go
  - internal/ui/remote_files_test.go
---

Show the transfer speed in the SFTP progress line

The remote file browser now appends a smoothed bytes-per-second rate to the status line while uploading or downloading.
