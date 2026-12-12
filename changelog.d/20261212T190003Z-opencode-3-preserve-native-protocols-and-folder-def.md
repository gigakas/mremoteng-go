---
timestamp: 2026-12-12T19:00:03Z
agent: opencode-3
files:
  - internal/profiles/profiles_test.go
  - internal/profiles/store.go
  - internal/transfer/transfer.go
  - internal/transfer/transfer_test.go
---

Preserve native protocols and folder defaults on export and clean invalid store cosmetics on load

Map every native protocol to its connection-model counterpart so XML and CSV round trips keep VNC, Telnet, RAW, Rlogin, HTTP and serial connections instead of rewriting them as SSH2; skip and report profiles that have no counterpart. Apply folder defaults through profiles.Resolve during export and expose ExportXML/ExportCSV results while keeping WriteXML/WriteCSV callers source-compatible. Drop invalid TabLayouts and Order entries on Store.Load so one corrupt cosmetic entry cannot block every future save.
