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

Default the SFTP request concurrency to 64

Sixty-four 32 KB requests in flight is the pkg/sftp default and reached 6 MB/s over a 60 ms link; sixteen starved a link whose server answers each read slowly. MREMOTENG_SFTP_CONCURRENCY still overrides it.
