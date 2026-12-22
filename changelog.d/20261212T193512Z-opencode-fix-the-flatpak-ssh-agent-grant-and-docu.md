---
timestamp: 2026-12-12T19:35:12Z
agent: opencode
files:
  - README.md
  - blueprint/audit-remediation.md
  - blueprint/backlog.md
  - packaging/flatpak/org.mremoteng.go.yml
  - packaging/flatpak/README.md
  - scripts/package-flatpak.sh
---

Fix the Flatpak SSH agent grant and document the missing FreeRDP

The Flatpak granted the SSH agent with --filesystem=xdg-run/ssh-auth, a path the agent socket does not occupy; the proper finish arg is --socket=ssh-auth, which Flatpak documents for flatpak run(1) and which exports SSH_AUTH_SOCK into the sandbox. FreeRDP cannot be added honestly: the bundle needs xfreerdp3, the org.gnome.Platform runtime does not ship it, and a module requires pinned upstream source data (archive URL plus published sha256, or a git URL with tag and commit) that the repository does not carry and that cannot be verified offline. The manifest therefore states the limitation instead of a guessed source, scripts/package-flatpak.sh warns at build time when no freerdp module is present, and the new packaging/flatpak/README.md records that RDP is unavailable there, which permissions already exist, and exactly what a module would need plus how to verify it. README, the L12 backlog entry and the audit-remediation list now say the same.
