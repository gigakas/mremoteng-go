---
timestamp: 2026-12-01T22:00:45Z
agent: claude-code
files:
  - internal/ui/remote_files.go
  - internal/ui/remote_files_test.go
---

Keep the progress bar where a failed SFTP transfer stopped

A failed or cancelled transfer used to park the bar at 100%, which looked like success next to the error. The bar now keeps the point it reached.
