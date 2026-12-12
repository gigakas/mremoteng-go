---
timestamp: 2026-12-12T19:13:37Z
agent: claude-code
files:
  - internal/profiles/profiles.go
  - internal/transfer/transfer.go
  - internal/transfer/transfer_test.go
  - internal/ui/properties.go
  - internal/ui/session_rdp.go
---

Keep the RDP domain and report file protection correctly

The native profile stores the domain through import, export, the form and the FreeRDP target. XML imports no longer claim every file was protected.
