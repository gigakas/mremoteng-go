---
timestamp: 2026-12-12T19:03:50Z
agent: claude-code
files:
  - internal/ui/storesync.go
  - internal/ui/dataloss_test.go
  - internal/ui/workspace.go
  - internal/ui/actions.go
  - internal/ui/folders.go
  - internal/ui/rdp_options.go
  - internal/ui/serial.go
  - internal/ui/embed.go
---

Stop losing connection settings on save and folder changes

Audit findings: Save keeps the RDP and serial settings; renaming or deleting a folder moves or removes its defaults, collapsed state and order; open tabs follow moves and renames; temporary connections are not written to the store; deleted connections lose their stored password; a resize queued after an embedded window closed no longer panics, and the embed trace is opt-in.
