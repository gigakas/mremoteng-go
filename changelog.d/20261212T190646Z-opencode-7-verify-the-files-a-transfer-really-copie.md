---
timestamp: 2026-12-12T19:06:46Z
agent: opencode-7
files:
  - internal/protocol/ssh/verify.go
  - internal/protocol/ssh/verify_test.go
  - scripts/package-rpm.sh
  - scripts/package-flatpak.sh
---

Verify the files a transfer really copies and fix the RPM packaging metadata

Checksum verification reported success after hashing nothing when the local root was a symlink to a directory, skipped symlinked files that upload copies, failed downloads whose local folder held extra files, and aborted on names with a backslash or newline. Resolve the root, follow file symlinks, drive downloads from the remote tree through a new VerifyDownload method, and parse GNU escaped sha256sum lines. RPM and Flatpak packaging now look for the Go-arch tarball and the spec uses Fedora dependency names.
