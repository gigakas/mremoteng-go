---
timestamp: 2026-12-29T11:18:02Z
agent: opencode
files:
  - internal/ui/actions.go
  - internal/ui/folders.go
  - internal/ui/fullscreen_key.go
  - internal/ui/inuse.go
  - internal/ui/order.go
  - internal/ui/rdp_options.go
  - internal/ui/repair.go
  - internal/ui/serial.go
  - internal/ui/session.go
  - internal/ui/session_rdp.go
  - internal/ui/shell.go
  - internal/ui/shell_tabs.go
  - internal/ui/storesync.go
  - internal/ui/transfer.go
  - internal/ui/windows.go
  - internal/ui/windows_test.go
---

Open multiple windows on the same connection workspace

Add File > New Window (Ctrl+Shift+N). Each window keeps its own tabs and sessions while sharing one connection workspace, credentials and profile-store lock. Saved edits propagate to the other windows and stale forms cannot overwrite newer changes. The first open window owns the saved tab layout.
