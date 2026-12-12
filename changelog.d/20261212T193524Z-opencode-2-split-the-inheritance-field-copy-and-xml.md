---
timestamp: 2026-12-12T19:35:24Z
agent: opencode-2
files:
  - internal/connection/inheritance.go
  - internal/serialize/xml/deserialize.go
---

Split the inheritance field copy and XML deserializer into focused helpers

Pure refactoring of the two remaining functions in scope longer than 50 lines, with no behaviour change. InheritanceFlags.apply in internal/connection/inheritance.go keeps its exact field-by-field flag loop but delegates to applyAppearance, applyConnection, applyProtocol, applyRDPSession, applyRDGateway, applyDisplay, applyRedirection, applyMisc and applyVNC, grouped by the sections of the flag and value structs. The helpers stay non-reflective and take pointers, because passing the 700-byte ConnectionValues and the flag set by value at every call measured about 25 percent slower per Effective (benchmark unchanged at roughly 400 ns with zero allocations). The assignment set and order are identical to the previous code, verified against HEAD. Deserialize in internal/serialize/xml/deserialize.go now delegates envelope parsing and root validation to unmarshalEnvelope, Protected-attribute authentication to openDocumentCipher, and full-file payload handling to documentNodes; error values and wrapping text are unchanged, so XML attribute handling, version support and C# field parity are untouched. Existing characterization tests (the per-flag reflection test and the deserializer error-path tests) cover both functions; no tests needed to be added.
