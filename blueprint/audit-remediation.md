# Audit remediation plan

Source: `auditory/linux-project-20261212-claude-code.md` (finding numbers
below). Authorized by the user on 2026-12-12, including OpenCode delegation and
parallel agents. Base: `8fa01ee` (findings 1-3 already fixed).

## Units and status (2026-12-12)

| Unit | Agent | Scope | Status |
|---|---|---|---|
| R1 SSH client | opencode | findings 4, 6, 10 (API), 14 | done |
| R2 VNC and Telnet | opencode-2 | findings 5, 6, 13 | done |
| R3 Import, export, store | opencode-3 | findings 7, 8, 15 | done |
| R4 Session UI | claude-code | findings 10-12, 16-18, UI audit items | done |
| R5 RDP domain | claude-code | finding 9 | done |
| R6 Build and docs | claude-code | toolchain pin, release gate, finding 20 | done |
| R7 Serialization | opencode-4 | data core audit items | done |
| R8 Export, import, transfers, drag | opencode-5 | UI audit items | done |
| R9 Terminal and serial | opencode-6 | rest-of-project audit items | done |
| R10 Verification and packaging | opencode-7 | rest-of-project audit items | done |
| R11 Single instance | claude-code | store lock | done |
| R12 Terminal traffic | claude-code subagent | input off the UI thread, bounded output | done |
| R13 Flatpak | opencode | SSH agent socket, FreeRDP documented | done |
| R14 Long functions | opencode-2 | finding 19 | done |
| A1-A3 Audits | claude-code subagents | UI, data core, the rest | done |

## Open

Needs a decision (parity with the C# application):

- Unknown protocol values in a file (for example `ICA`) become RDP and are saved
  as such.
- A local password on a top-level node flagged `InheritPassword` is dropped on
  save.
- KDF iteration counts above 1,000,000 are now rejected on import.

Not assigned:

- A flood of terminal output stays usable but not smooth: `trackScroll` in
  `internal/terminal` snapshots the screen every few lines.
- The Flatpak still does not provide FreeRDP, so RDP is unavailable in that
  bundle (documented in `packaging/flatpak/README.md`); the SSH agent socket is
  now exported with `--socket=ssh-auth`.
- Vault iteration count (needs a migration).
- Performance notes of the original audit (screen snapshots, VNC buffers).

For the user:

- `govulncheck` and `staticcheck` were not run.
- Human usability acceptance, and a look at the changed UI on screen.

## Rules for every unit

- A failing regression test first, then the fix.
- No commits; the lead reviews the diff and integrates it.
- `./scripts/check.sh` green, one changelog fragment per unit.
- No new dependencies.
