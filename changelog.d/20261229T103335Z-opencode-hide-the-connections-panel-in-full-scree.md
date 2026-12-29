---
timestamp: 2026-12-29T10:33:35Z
agent: opencode
files:
  - internal/ui/fullscreen_key.go
  - internal/ui/shell.go
  - internal/ui/shell_shortcuts.go
  - internal/ui/specialkeys_test.go
  - internal/ui/terminal.go
  - internal/ui/terminal_test.go
---

Hide the connections panel in full screen

Hide the connections panel when entering full screen, toggle it there with Ctrl+Shift+F3, and restore its previous state on return to a window. Leave plain F3 available to sessions and send its xterm sequence from the terminal widget.
