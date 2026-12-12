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
| A1-A3 Audits | claude-code subagents | UI, data core, the rest | done |

## Open

Needs a decision (parity with the C# application):

- Unknown protocol values in a file (for example `ICA`) become RDP and are saved
  as such.
- A local password on a top-level node flagged `InheritPassword` is dropped on
  save.
- KDF iteration counts above 1,000,000 are now rejected on import.

Not assigned:

- A second running instance can overwrite the store (no lock).
- Terminal input is written on the UI thread.
- Terminal output backlog is unbounded.
- The Flatpak does not provide FreeRDP or the SSH agent socket.
- Vault iteration count (needs a migration) and finding 19 (refactoring).
- Performance notes of the original audit (screen snapshots, VNC buffers).

For the user:

- `govulncheck` and `staticcheck` were not run.
- Human usability acceptance, and a look at the changed UI on screen.

## Rules for every unit

- A failing regression test first, then the fix.
- No commits; the lead reviews the diff and integrates it.
- `./scripts/check.sh` green, one changelog fragment per unit.
- No new dependencies.
