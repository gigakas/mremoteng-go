---
timestamp: 2026-12-01T20:41:59Z
agent: claude-code
files:
  - internal/protocol/ssh/files.go
---

Make SFTP uploads really concurrent

File.ReadFrom only pipelines writes when the reader exposes its size, which the progress and cancel wrappers hide, so uploads silently stayed serial. Call ReadFromWithConcurrency explicitly.
