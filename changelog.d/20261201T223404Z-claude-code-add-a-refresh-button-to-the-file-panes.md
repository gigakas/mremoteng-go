---
timestamp: 2026-12-01T22:34:04Z
agent: claude-code
files:
  - internal/protocol/ssh/files.go
  - internal/protocol/ssh/keepalive_test.go
  - internal/ui/filepane.go
  - internal/ui/filepane_test.go
  - internal/ui/remote_files.go
  - internal/ui/remote_files_test.go
---

Add a Refresh button to the file panes

Each pane of the transfer window gains a Refresh button next to Up and Open that re-lists the current directory, so files created or removed outside the window show up on demand.
