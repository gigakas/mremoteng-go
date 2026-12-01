---
timestamp: 2026-12-01T20:36:11Z
agent: claude-code
files:
  - internal/ui/remote_files.go
  - internal/ui/remote_files_test.go
  - internal/ui/shell.go
---

Let the SFTP transfer window be minimized and restored

The file transfer window gains a Minimize button. It hides the window while the SFTP session and any running copy continue, and leaves a status-bar button with the live progress and speed that restores it, so the terminal stays usable during a transfer.
