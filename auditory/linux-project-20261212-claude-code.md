# Audit — Linux preview, whole project

- **Date (UTC)**: 2026-12-12
- **Agent**: claude-code
- **Audited stage**: whole tree at version 0.6.13-linux-preview (not a single stage)
- **Commits covered**: up to 1c2af4f

Scope: protocols, vault, profile store, import/export, terminal, the main UI
connection and transfer paths, CI and scripts. Not every UI file was read.
Each finding is marked **[reproduced]** (temporary test injected with
`go test -overlay`, not committed) or **[read]** (from the code only).

## 1. Code quality

### Critical — data loss

1. **[reproduced] Remote delete follows symlinks.**
   `internal/protocol/ssh/files.go:151` uses `client.Stat`, so `removeAll`
   descends into a symlinked directory. Deleting a folder that contains a link
   removed a file outside that folder and reported no error. Use `Lstat` and
   remove links as files.
2. **[reproduced] "Create" overwrites an existing vault.**
   `internal/ui/vault.go:57` calls `vault.Create` and `Save` without checking
   `vault.Exists`; the dialog always offers Create. All stored passwords are
   lost and the old master password stops working.
3. **[reproduced] A failed or cancelled copy destroys the previous target.**
   `files.go:273` truncates the local file and `:285`/`:288` then remove it.
   Upload has the same shape (`:236`, `:250`, `:253`, read only). Write to a
   temporary name and rename on success.

### High

4. **[reproduced] An SSH agent blocks key files.** `ssh.go:314` and `:329`
   register several `publickey` methods; `x/crypto/ssh` tries each method name
   once. With an agent holding an unrelated key, a valid key file is never
   offered. Merge all signers into one `PublicKeysCallback`.
5. **[reproduced] A VNC server can crash the application.** A rectangle outside
   the framebuffer panics at `internal/protocol/vnc/vnc.go:323`, in a goroutine
   with no recover. **[read]** `:219` and `:316` also allocate from unbounded
   server-supplied sizes.
6. **[reproduced] Handshake timeouts are not enforced.** `ssh.go:39` says
   Timeout bounds the whole attempt, but only the TCP dial (`:237`) is bounded;
   `NewClientConn` (`:244`) has no deadline. A silent server held a 1 s probe
   for 6 s, until it closed. **[read]** VNC has the same gap.
7. **[read] Export changes protocols.** `internal/transfer/transfer.go:228` maps
   every non-RDP profile to SSH2, so VNC, Telnet, HTTP, serial and the others
   are exported as SSH.
8. **[read] Export ignores folder defaults.** `transfer.go:196-219` writes the
   raw profile; an inherited username or port is exported empty or unset
   (`profiles.Resolve` is not applied).
9. **[read] Import drops the RDP domain silently.** The native profile has no
   domain field (`transfer.go:93` counts only dropped passwords), and
   `internal/ui/session_rdp.go:45` never sets `Target.Domain`.
10. **[read] Trusting an unknown host freezes the UI and accepts any key.**
    `internal/ui/session.go:350` dials on the UI thread (up to 15 s or more, see
    6). `AcceptAnyHostKey` is not bound to the fingerprint the user approved,
    so a different key on the second connection receives the password. Verify
    against the approved fingerprint, in a goroutine, here and in
    `remote_files.go`.

### Medium

11. **[read] VNC ignores the vault.** `internal/ui/vnc.go:118` reads
    `p.password.Text` (from a worker goroutine) instead of `passwordFor()`.
12. **[read] Closing a tab while connecting leaks the session.**
    `shell_tabs.go:31` forgets the panel; the pending `applyConnect`
    (`session.go:332`) then attaches a session, or an embedded X11 window, to a
    panel nothing will close. The VNC, stream and web paths look the same.
13. **[read] Telnet parser loses state between reads.**
    `internal/protocol/telnet/telnet.go:105-127`: an IAC split across packets is
    dropped and its command bytes are printed; subnegotiation (SB ... SE) bodies
    leak into the terminal.
14. **[read] No `keyboard-interactive` authentication, and passphrase-protected
    key files are skipped without a message** (`ssh.go:320-331`).
15. **[read] A stored layout that fails validation blocks every save.**
    `Store.Load` does not validate `TabLayouts` or `Order`; `Save` does.

### Low

16. **[read]** `rdp.go:179-192` calls `cmd.Wait` while another goroutine still
    reads the pipe, which can truncate the diagnostic shown to the user
    (`webview.go` does the same).
17. **[read]** `sessionClosed` (`session.go:406`) does not check which session
    ended, unlike the VNC and stream handlers.
18. **[read]** `internal/ui/terminal.go:216` writes to a fixed path in `/tmp`
    when `MRE_TRACE_RESIZE` is set.
19. Ten functions exceed the 50-line guideline; the largest is
    `internal/connection/inheritance.go:184` (242 lines).
20. `AGENTS.md` still says the application "manages profiles only", which is no
    longer true.

### Test coverage (`go test -tags x11 -cover`)

Internal packages: 70-93 % (ui 70.2, webview 69.8, ssh 72.6, vnc 74.1).
`cmd/mremoteng-webview` has no tests. The defects above sit on paths without a
negative test: symlinks, pre-existing targets, existing vault, agent plus key
file, malformed server data.

## 2. Performance

- No benchmarks were run.
- **[read]** `terminal.go` `trackScroll` snapshots the whole screen per chunk and
  reallocates both history slices once the 2000-line limit is exceeded.
- **[read]** `vnc.go:316` allocates a buffer per rectangle and converts pixel by
  pixel through `PixOffset`; `ui/vnc.go` repaints on every message while the
  reader goroutine writes the same image (unsynchronised).
- PTY output is already coalesced before reaching the UI (`pumpBytes`), and SFTP
  uses concurrent requests.

## 3. Architecture

- Package boundaries are clean: protocols do not import the UI; FreeRDP and
  WebKit stay in external processes; RDP passwords travel by stdin.
- The native profile model is narrower than the protocol set and the XML model
  (findings 7-9). Deciding what a profile must carry should precede more
  import/export work.
- `vt10x` (last revision 2022) and `xgb` (2021) show no recent upstream activity.
- CI runs `check.sh` and `smoke.sh`, but `package-linux.yml` publishes a release
  on a tag without depending on them.
- `go.mod` declares `go 1.25.0` with no `toolchain` line and both workflows use
  it as `go-version-file`, so released binaries are likely built without later
  standard library security patches.
- Vault PBKDF2 uses 210,000 iterations (`vault.go:27`); current OWASP guidance
  for PBKDF2-SHA256 is 600,000.
- Human usability acceptance (L1, L4) is still pending.

## 4. Evidence

- `./scripts/check.sh`: OK (gofmt, vet, `go test -race`).
- `./scripts/smoke.sh`: OK, run before this audit and its changelog fragment
  were added.
- `go test -tags x11 -race -count=1 ./...`: OK.
- `govulncheck` and `staticcheck`: **not run** (blocked by the session's
  permission mode). Dependency vulnerabilities are therefore unassessed.
- New tests in this stage: none; this audit changes no code.

## 5. Verdict

- [ ] Stage closed unconditionally
- [ ] Stage closed with pending actions (listed below)
- [x] Stage NOT closed — rework required

Findings 1-3 can destroy user data and should be fixed before another release.

## 6. Pending actions

Suggested owner for all: the lead of the active track.

1. Fix 1, 2 and 3, each with a regression test.
2. Fix 4, 5, 6 and 10.
3. Fix 7, 8 and 9, or warn the user before exporting or importing.
4. Fix 11-15.
5. Run `govulncheck` and `staticcheck`, consider adding them to CI, pin a patched
   toolchain and make the release job depend on the checks.
6. Update `AGENTS.md`.
