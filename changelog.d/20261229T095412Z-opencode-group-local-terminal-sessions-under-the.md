---
timestamp: 2026-12-29T09:54:12Z
agent: opencode
files:
  - internal/ui/actions.go
  - internal/ui/local_pty_linux.go
  - internal/ui/local_pty_other.go
  - internal/ui/local_terminal.go
  - internal/ui/local_terminal_linux_test.go
  - internal/ui/menu.go
  - internal/ui/panes.go
  - internal/ui/screen_test.go
  - internal/ui/session.go
  - internal/ui/shell.go
  - internal/ui/shell_tabs.go
  - internal/ui/specialkeys.go
  - internal/ui/treerow.go
---

Group local terminal sessions under the built-in connection

Add a built-in Local Terminal row on Linux. Each activation or use of the group’s add button opens an independent interactive shell in a new subtab, backed by a resizable PTY. Closing a subtab ends its shell, and closing the group ends its remaining shells. Local terminals are not saved as connections or reopened at startup.
