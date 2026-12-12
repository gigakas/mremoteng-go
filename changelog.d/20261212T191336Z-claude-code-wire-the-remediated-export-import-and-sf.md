---
timestamp: 2026-12-12T19:13:36Z
agent: claude-code
files:
  - internal/ui/transfer.go
  - internal/ui/workspace.go
  - internal/ui/storesync.go
  - internal/ui/remote_files.go
  - internal/ui/drop.go
  - internal/ui/drop_test.go
  - internal/ui/dataloss_test.go
---

Wire the remediated export, import and SFTP paths into the UI

Export applies folder defaults; Replace drops old folder defaults and vault secrets; dropping outside every row returns to the root; SFTP trusts only the approved fingerprint; downloads verify against the remote side.
