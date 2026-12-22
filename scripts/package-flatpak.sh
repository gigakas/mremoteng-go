#!/usr/bin/env bash
# Build a Flatpak bundle from the release tarball.
#
# Usage: scripts/package-flatpak.sh
#   Run scripts/release.sh first: this unpacks dist/mremoteng-go-<version>-linux-<arch>.tar.gz
#   into packaging/flatpak/build/ and hands it to flatpak-builder, using
#   packaging/flatpak/org.mremoteng.go.yml.
#
# Known limits:
# - The manifest declares a local `dir` source, so nothing is downloaded. A real Flatpak
#   also needs runtime org.gnome.Platform (>= 47) and the Sdk installed; without them
#   flatpak-builder stops at the first step, which this script reports instead of hiding.
# - The bundle does not provide FreeRDP: the GNOME runtime has no xfreerdp3, so RDP is
#   unavailable in the Flatpak. Adding it needs a pinned upstream FreeRDP source (URL
#   plus published sha256, or a git tag/commit) that is not in this repository and
#   cannot be verified offline; packaging/flatpak/README.md lists what is missing.
#   SSH, VNC, Telnet and HTTP work, including SSH agent authentication via the
#   manifest's --socket=ssh-auth.
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"

version=$(cat VERSION 2>/dev/null || echo devel)
arch=$(uname -m)
# release.sh names the tarball after the Go architecture (amd64), not after
# uname -m (x86_64), so the two must not be used interchangeably.
case "$arch" in
    x86_64) goarch=amd64 ;;
    aarch64) goarch=arm64 ;;
    *) goarch=$arch ;;
esac
tarball="dist/mremoteng-go-${version}-linux-${goarch}.tar.gz"
build_dir="packaging/flatpak/build"
manifest="packaging/flatpak/org.mremoteng.go.yml"
repo_dir="${FLATPAK_REPO:-dist/flatpak-repo}"
bundle="dist/mremoteng-go-${version}-${arch}.flatpak"

if ! command -v flatpak-builder >/dev/null 2>&1; then
    cat >&2 <<EOF
package-flatpak: flatpak-builder is not installed.
  Debian/Ubuntu: sudo apt install flatpak flatpak-builder
  Fedora/RHEL:   sudo dnf install flatpak flatpak-builder
  Then: flatpak remote-add --if-not-exists flathub https://flathub.org/repo/flathub.flatpakrepo
        flatpak install flathub org.gnome.Platform org.gnome.Sdk
Nothing was built.
EOF
    exit 2
fi

if [ ! -f "$tarball" ]; then
    echo "package-flatpak: $tarball is missing; run scripts/release.sh first." >&2
    exit 2
fi

if ! grep -q 'name: freerdp' "$manifest"; then
    echo "package-flatpak: note: RDP is unavailable in this bundle: the manifest has no" >&2
    echo "  FreeRDP module and the GNOME runtime does not ship xfreerdp3." >&2
    echo "  See packaging/flatpak/README.md for the source data a module would need." >&2
fi

rm -rf "$build_dir"
mkdir -p "$build_dir"
tar -C "$build_dir" --strip-components=1 -xzf "$tarball"

# The manifest points at a directory whose name carries the version, so the source path is
# filled in here rather than kept in a placeholder nobody updates.
staged="packaging/flatpak/source"
rm -rf "$staged"
cp -r "$build_dir" "$staged"
sed "s|../../dist/mremoteng-go-PLACEHOLDER|../source|" "$manifest" >"$build_dir/manifest.yml"

flatpak-builder --force-clean --repo="$repo_dir" "$build_dir/build" "$build_dir/manifest.yml"
flatpak build-bundle "$repo_dir" "$bundle" org.mremoteng.go
(cd dist && sha256sum "$(basename "$bundle")" >"$(basename "$bundle").sha256")
rm -rf "$staged"
echo "package-flatpak: $bundle"
