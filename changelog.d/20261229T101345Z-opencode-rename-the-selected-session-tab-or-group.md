---
timestamp: 2026-12-29T10:13:45Z
agent: opencode
files:
  - internal/ui/local_terminal.go
  - internal/ui/local_terminal_linux_test.go
  - internal/ui/shell.go
  - internal/ui/shell_shortcuts.go
  - internal/ui/shell_tabs.go
---

Rename the selected session tab or group with F2

Route bare F2 through the window when the tab selection owns the interaction and no session or text field has keyboard focus. Open the existing rename dialog for the selected tab, local subtab or terminal group.
