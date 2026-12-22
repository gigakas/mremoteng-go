---
timestamp: 2026-12-12T18:59:49Z
agent: claude-code
files:
  - internal/ui/attempts.go
  - internal/ui/lifecycle_test.go
  - internal/ui/session.go
  - internal/ui/session_rdp.go
  - internal/ui/vnc.go
  - internal/ui/stream.go
  - internal/ui/serial.go
  - internal/ui/webview.go
  - internal/ui/terminal.go
  - internal/protocol/rdp/rdp.go
  - internal/protocol/rdp/output_test.go
  - internal/protocol/webview/webview.go
  - blueprint/audit-remediation.md
---

Release late sessions, use the vault for VNC and keep client diagnostics complete

Audit findings 11, 12, 16, 17 and 18: a connection that completes after its tab was closed is now closed; VNC falls back to the vault; the end of an earlier SSH session no longer drops the current one; FreeRDP and web view output is complete after Wait; the resize trace moves from /tmp to the user cache. Adds the remediation plan.
