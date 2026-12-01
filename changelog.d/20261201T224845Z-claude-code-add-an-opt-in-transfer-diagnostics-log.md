---
timestamp: 2026-12-01T22:48:45Z
agent: claude-code
files:
  - internal/protocol/ssh/files.go
  - internal/protocol/ssh/keepalive_test.go
  - internal/protocol/ssh/ssh.go
  - internal/protocol/ssh/tcpinfo_linux.go
  - internal/protocol/ssh/tcpinfo_other.go
  - internal/protocol/ssh/trace.go
  - internal/protocol/ssh/trace_test.go
---

Add an opt-in transfer diagnostics log

Setting MREMOTENG_TRANSFER_LOG to a file path records, once per second while a connection moves data, the bytes in and out, the read and write counts and the kernel TCP state (rtt, cwnd, unacked, retransmissions, rto), plus an event line per file copy and when a keepalive closes a dead connection. Off by default and never fails a transfer.
