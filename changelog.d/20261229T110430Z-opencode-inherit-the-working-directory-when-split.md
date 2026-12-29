---
timestamp: 2026-12-29T11:04:30Z
agent: opencode
files:
  - internal/ui/local_pty_linux.go
  - internal/ui/local_pty_other.go
  - internal/ui/local_terminal.go
  - internal/ui/local_terminal_linux_test.go
  - internal/ui/session.go
  - internal/ui/panes.go
---

Inherit the working directory when splitting a local terminal

Launch a split local shell in the source pane’s current working directory, including after cd and in paths with spaces. New standalone local terminals still start in the home directory.
