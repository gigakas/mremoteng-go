---
timestamp: 2026-12-12T19:29:48Z
agent: claude-code
files:
  - internal/profiles/lock.go
  - internal/profiles/lock_test.go
  - internal/ui/inuse.go
  - internal/ui/inuse_test.go
  - cmd/mremoteng/main.go
---

Refuse a second instance on the same connection store

Every save rewrites the whole document, so two running copies discarded each other's changes. A flock beside the store lets only the first one open it; the second shows a notice.
