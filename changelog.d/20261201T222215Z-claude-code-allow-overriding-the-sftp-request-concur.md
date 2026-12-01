---
timestamp: 2026-12-01T22:22:15Z
agent: claude-code
files:
  - internal/protocol/ssh/files.go
  - internal/protocol/ssh/keepalive_test.go
---

Allow overriding the SFTP request concurrency with an environment variable

MREMOTENG_SFTP_CONCURRENCY (1 to 128, default 16) sets how many 32 KB requests a transfer keeps in flight, so the value a given link or tunnel tolerates can be found without rebuilding.
