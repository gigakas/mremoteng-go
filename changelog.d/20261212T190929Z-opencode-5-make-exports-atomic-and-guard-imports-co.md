---
timestamp: 2026-12-12T19:09:29Z
agent: opencode-5
files:
  - internal/ui/transfer.go
  - internal/ui/remote_files.go
  - internal/ui/drop.go
  - internal/ui/treerow.go
  - internal/ui/transfer_export_test.go
  - internal/ui/transfer_import_test.go
  - internal/ui/remote_files_ops_test.go
  - internal/ui/drop_test.go
---

Make exports atomic and guard imports, copies, transfers and drag and drop

Unit R8 of the Linux-preview audit remediation. Export no longer uses Fyne's save dialog, whose writer truncates the chosen file before the callback runs: it picks a folder and a file name, asks for the optional XML password, builds the document in memory and only then writes through a temporary file renamed into place, and it refuses to start when the store failed to load. Import previews without a usable connection no longer offer Replace, Replace asks for confirmation naming how many existing connections it removes, and applyImport refuses a replace that would leave nothing. Remote delete, rename and mkdir now run off the UI thread, always refresh the pane (including after a partial delete) and continue past the first failed delete. Uploads and downloads ask before replacing files that already exist in the destination pane. A second transfer is refused while one runs instead of sharing its progress bar and cancel function. Tree rows now implement fyne.Draggable's no-argument DragEnd, so drag and drop works at all; a drop resolves the row under the pointer (a sibling connection lands in its folder instead of the root), a gesture under 8 pixels is ignored, and pooled rows forget their previous uid so a stale registration cannot match the wrong folder. Regression tests were added first for every finding.
