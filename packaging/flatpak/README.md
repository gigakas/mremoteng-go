# Flatpak packaging

`org.mremoteng.go.yml` is the manifest used by `scripts/package-flatpak.sh`;
both take the application and the WebKit helper from the release tarball, so
the Flatpak build itself downloads nothing apart from the GNOME runtime and SDK.
Because the manifest uses a local `dir` source, a build needs
`scripts/release.sh` to have produced `dist/mremoteng-go-<version>-linux-<arch>.tar.gz`
first.

```bash
./scripts/release.sh
./scripts/package-flatpak.sh
```

The script stops with the package list when `flatpak-builder` is missing and
explains the required runtime and SDK (`org.gnome.Platform` and `org.gnome.Sdk`,
version 47). It has not produced a bundle on this machine, which has no
`flatpak-builder`.

## What the bundle provides

- Both binaries (`mremoteng`, `mremoteng-webview`), the desktop entry and the
  scalable icon.
- Network access for all protocols, the X11 and Wayland sockets, and the config
  directory that holds `profiles.json` and the Fyne preferences.
- The SSH agent socket through the `--socket=ssh-auth` finish arg. `ssh-auth` is
  one of the socket names documented for `flatpak run --socket` in
  `flatpak-run(1)`; Flatpak mounts the agent socket and exports `SSH_AUTH_SOCK`
  inside the sandbox, which `internal/protocol/ssh` reads. The previous
  `--filesystem=xdg-run/ssh-auth` grant could not work: the agent socket lives at
  an arbitrary host path (`$XDG_RUNTIME_DIR/...` or `/tmp/ssh-.../agent.*`), not
  at a fixed `ssh-auth` path under the runtime directory.
- `~/.ssh` read-only, for `known_hosts` and key files. It stays read-only on
  purpose: an unknown host key is approved per session in the UI and is never
  written back to the host's `known_hosts`.

## RDP is not available in the Flatpak

The application implements RDP by launching an external FreeRDP client found on
`PATH` — `xfreerdp3`, then `xfreerdp`, then `wlfreerdp`
(`internal/protocol/rdp/rdp.go`). Inside the sandbox the host's `/usr/bin` is not
visible, the `org.gnome.Platform` runtime does not ship FreeRDP, and this
manifest adds no FreeRDP module. An RDP session in the Flatpak therefore fails
with the missing-client error; it does not fall back to anything. SSH, VNC,
Telnet, RAW and HTTP are implemented in Go and are unaffected.

RDP remains available in the `.deb` and the rpm, which declare the FreeRDP
dependency, and in the tarball, which uses the FreeRDP installed on the system.

No FreeRDP module is added here because a Flatpak build must pin its sources: an
archive URL plus the sha256 published with that release, or a git URL plus a
release tag and commit. This repository carries no such data for FreeRDP, and a
guessed URL, version or digest would be worse than an honest gap.

### What a FreeRDP module needs

1. **Pinned source data from upstream.** The URL and sha256 of the FreeRDP
   release tarball, or the git URL with the release tag and commit id, taken
   from the release that is actually built. Nothing can be copied from this
   repository or from the host's installed `xfreerdp3` binary; the values must
   be read from the upstream release and verified at build time (a wrong digest
   makes `flatpak-builder` stop, which is the check).
2. **A `modules:` entry** that builds FreeRDP 3.x with the X11 client and
   installs `xfreerdp3` into `/app/bin`, together with the shared libraries it
   needs under `/app/lib`. The app's process launch and `/parent-window`
   embedding are unchanged by the sandbox.
3. **Build dependencies** in `org.gnome.Sdk` or as extra modules for FreeRDP's
   CMake configure step: at least a C toolchain, CMake and the OpenSSL and
   X11/XKB development headers, plus whatever the chosen FreeRDP version's
   optional features (CUPS, PulseAudio, Kerberos, …) require. The exact list
   follows from that version's CMake checks and can only be confirmed by a real
   build; it is intentionally not listed as verified here.
4. **Existing permissions are enough.** `--socket=x11` (needed because
   `xfreerdp3` is an X11 client) and `--share=network` are already declared.
   No extra finish arg is required for a child process started by the app.
5. **Verification** once such a module exists:
   `flatpak run --command=xfreerdp3 org.mremoteng.go --version`, followed by one
   real RDP session from the bundle. Copying `/usr/bin/xfreerdp3` from the host
   is not an option: it is not reproducible and its libraries are outside the
   runtime.

FreeRDP is Apache-2.0 and stays an external process; the application never links
`libfreerdp`.

## Verification status

As of 2026-12-12, `packaging/flatpak/org.mremoteng.go.yml` and
`scripts/package-flatpak.sh` are syntax-checked (`bash -n`) but no bundle has
been built, because `flatpak-builder` is not installed. The SSH agent grant is
the documented `--socket=ssh-auth` finish arg, not an end-to-end tested path.
After the first successful build, check it with:

```bash
flatpak run --command=sh org.mremoteng.go -c \
    'echo "$SSH_AUTH_SOCK"; test -S "$SSH_AUTH_SOCK" && echo "agent socket reachable"'
```

That command should print the exported socket path and confirm that the socket is
there. Agent authentication itself is then verified by connecting over SSH in the
application with a key that the host agent holds; a running `ssh-agent` with at
least one such key is required on the host. `ssh-add` is not assumed to be inside
the runtime.
