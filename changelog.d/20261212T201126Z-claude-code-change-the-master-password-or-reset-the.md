---
timestamp: 2026-12-12T20:11:26Z
agent: claude-code
files:
  - internal/vault/admin.go
  - internal/vault/admin_test.go
  - internal/vault/vault.go
  - internal/ui/vault.go
  - internal/ui/vault_admin.go
  - internal/ui/vault_admin_test.go
  - README.md
---

Change the master password or reset the credential vault from the UI

Changing re-encrypts with a fresh salt and keeps the secrets. Resetting needs the word RESET and renames the old file instead of deleting it.
