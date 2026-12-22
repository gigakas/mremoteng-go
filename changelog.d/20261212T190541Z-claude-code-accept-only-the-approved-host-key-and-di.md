---
timestamp: 2026-12-12T19:05:41Z
agent: claude-code
files:
  - internal/ui/session.go
  - internal/ui/session_test.go
---

Accept only the approved host key and dial the retry off the UI thread

Audit finding 10, session tab part: after approving an unknown SSH host the retry pins that SHA-256 fingerprint instead of accepting any key, and no longer blocks the window.
