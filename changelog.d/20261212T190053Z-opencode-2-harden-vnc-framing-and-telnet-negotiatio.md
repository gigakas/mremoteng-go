---
timestamp: 2026-12-12T19:00:53Z
agent: opencode-2
files:
  - internal/protocol/telnet/telnet.go
  - internal/protocol/telnet/telnet_test.go
  - internal/protocol/vnc/vnc.go
  - internal/protocol/vnc/vnc_test.go
---

Harden VNC framing and Telnet negotiation parsing

Reject VNC rectangles outside the framebuffer and bound server-supplied security reason, cut text and framebuffer sizes so a hostile server cannot panic or exhaust the client. Apply Config.Timeout to the whole VNC handshake and clear the deadline before the interactive session. Keep Telnet parser state between reads and consume IAC SB ... IAC SE subnegotiation without leaking it into the terminal.
