---
timestamp: 2026-12-12T19:14:56Z
agent: claude-code
files:
  - internal/ui/sessionstate.go
  - internal/ui/password_mask_test.go
---

Hide a revealed session password when connecting

The field is disabled during a session and Fyne's reveal button ignores disabled entries, so a visible password could not be hidden.
