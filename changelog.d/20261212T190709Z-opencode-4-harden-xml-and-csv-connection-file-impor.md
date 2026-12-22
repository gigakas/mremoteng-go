---
timestamp: 2026-12-12T19:07:09Z
agent: opencode-4
files:
  - internal/security/aead.go
  - internal/security/aead_test.go
  - internal/security/security.go
  - internal/serialize/csv/columns.go
  - internal/serialize/csv/csv.go
  - internal/serialize/csv/csv_test.go
  - internal/serialize/xml/deserialize.go
  - internal/serialize/xml/deserialize_test.go
  - internal/serialize/xml/serialize_node.go
  - internal/serialize/xml/serialize_node_test.go
---

Harden XML and CSV connection-file import parsing

Second-audit R7 fixes: cap a file-supplied KdfIterations at 1,000,000 before any PBKDF2 work and reject a whitespace-only Protected attribute, so a hostile XML cannot stall an import or skip the password check. Strip a UTF-8 BOM from CSV input and expand the merged RedirectDiskDrivesCustomRedirectPorts header in the header-led path to keep names, passwords and inheritance columns aligned. Store the canonical spelling of case-insensitive CSV enums, remove CR/LF from serialized CSV values so rows cannot split, reject folder nesting deeper than 100 levels, and default a missing Port column to the protocol default as the XML decoder does. Fix lowerFirst corrupting an already lowercase RdpVersion. Every fix has a regression test; C# CSV column order, XML attributes and the corpus round trip are unchanged.
