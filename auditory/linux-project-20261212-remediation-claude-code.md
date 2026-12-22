# Audit — Linux preview, remediation of the whole-project audit

- **Date (UTC)**: 2026-12-12
- **Agent**: claude-code (integration and review); units delegated to opencode
- **Audited stage**: remediation of `linux-project-20261212-claude-code.md`
- **Commits covered**: `8fa01ee` plus the uncommitted working tree of
  `fix/data-loss-defects`

## 1. Code quality

- Findings 1-18 and 20 of the previous audit have a fix. Finding 19 (functions
  over 50 lines) is open.
- Three further read-only audits (UI, data core, the rest) reported more
  defects; `blueprint/audit-remediation.md` lists what was fixed and what stays
  open, including data-loss risk from a second running instance.
- Delegated diffs were reviewed before integration. The review restored
  drop-to-root in `internal/ui/drop.go`, which one unit had removed against
  `blueprint/linux-preview.md`.

## 2. Performance

No benchmarks were run. Terminal output backlog and terminal input on the UI
thread remain open.

## 3. Architecture

- Package boundaries are unchanged and no dependency was added.
- The native profile gained `domain` (optional JSON field, older stores load).
- `go.mod` pins `toolchain go1.26.5`; the release workflow runs `check.sh`.
  Neither workflow change has run on GitHub.

## 4. Evidence

- `./scripts/check.sh`: OK (gofmt, vet, `go test -race`).
- `./scripts/smoke.sh`: fails only at the changelog check, because the
  regenerated `CHANGELOG.md` is not staged.
- Not verified: no real SSH, VNC, Telnet or serial server; the application was
  not relaunched; packaging scripts were syntax-checked, not executed.
- `govulncheck` and `staticcheck`: not run.
- New tests: regression tests in the packages touched by each unit.

## 5. Verdict

- [ ] Stage closed unconditionally
- [x] Stage closed with pending actions (listed below)
- [ ] Stage NOT closed — rework required

## 6. Pending actions

The open list in `blueprint/audit-remediation.md`. Suggested owner: the lead of
the active track; the three parity questions belong to the user.
