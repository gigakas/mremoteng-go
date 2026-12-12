---
timestamp: 2026-12-12T18:53:15Z
agent: claude-code
files:
  - internal/protocol/ssh/files.go
  - internal/protocol/ssh/replace.go
  - internal/protocol/ssh/replace_test.go
  - internal/vault/vault.go
  - internal/vault/vault_test.go
---

Fix three data-loss defects in remote delete, file copies and the vault

Remote delete no longer follows symlinks. Uploads and downloads fill a temporary file and rename it over the destination, so a failed or cancelled copy keeps the previous file. Creating a vault is refused when a credential file already exists.
