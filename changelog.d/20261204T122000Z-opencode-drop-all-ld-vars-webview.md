---
timestamp: 2026-12-04T12:20:00Z
agent: opencode
files:
  - internal/protocol/webview/webview.go
  - internal/protocol/webview/webview_test.go
---

Drop all LD_* variables when launching the webview helper to avoid snap loader contamination.
