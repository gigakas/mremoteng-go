---
timestamp: 2026-12-12T19:44:38Z
agent: claude-code-2
files:
  - internal/ui/backpressure_test.go
  - internal/ui/helpers_test.go
  - internal/ui/inputqueue.go
  - internal/ui/session.go
  - internal/ui/session_test.go
  - internal/ui/sessionstate.go
  - internal/ui/stream.go
  - internal/ui/stream_test.go
  - internal/ui/terminal_test.go
---

Keep stalled input and output floods from freezing terminal sessions

SSH, Telnet, RAW, rlogin and serial input and SSH resizes are written by a per-session goroutine in order, with queued input bounded at 1 MiB (an idle session accepts a paste of any size). Session transports close without blocking the window for more than 200 ms. Terminal output waiting to be drawn is bounded at 32 KiB, after which the reader blocks.
