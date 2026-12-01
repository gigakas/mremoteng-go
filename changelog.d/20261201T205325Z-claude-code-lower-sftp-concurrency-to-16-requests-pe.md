---
timestamp: 2026-12-01T20:53:25Z
agent: claude-code
files:
  - internal/protocol/ssh/files.go
  - internal/protocol/ssh/transfer_concurrency_test.go
---

Lower SFTP concurrency to 16 requests per file

64 in-flight 32 KB requests queued about 2 MB on a slow uplink, which inflates latency and can leave a transfer stalled while the connection stays up. Sixteen requests still exceed the bandwidth-delay product. Adds a large-file round-trip test with the production client options.
