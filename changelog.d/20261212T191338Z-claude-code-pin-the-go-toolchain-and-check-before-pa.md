---
timestamp: 2026-12-12T19:13:38Z
agent: claude-code
files:
  - go.mod
  - .github/workflows/package-linux.yml
  - AGENTS.md
---

Pin the Go toolchain and check before packaging a release

go.mod pins go1.26.5, the package workflow runs check.sh before building, and AGENTS.md no longer says the app only manages profiles.
