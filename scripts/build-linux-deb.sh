#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
arch=$(dpkg --print-architecture)
preview_base=$(sh scripts/preview-base.sh)
generation=$(sed -n 's/^const AgentGeneration = //p' internal/localapi/runtime.go)
revision=${KRASIS_DEB_REVISION:-1}
case "$revision" in [1-9]|[1-9][0-9]) ;; *) exit 2 ;; esac
suffix=
if [ "$revision" != 1 ]; then suffix="-r$revision"; fi
stage=$(mktemp -d)
trap 'rm -rf -- "$stage"' EXIT
root="$stage/package"
bin="$root/usr/lib/krasis"
mkdir -p "$bin" "$root/DEBIAN" "$root/usr/bin"
npm --prefix frontend ci --no-audit --no-fund
VITE_KRASIS_PLATFORM=linux npm --prefix frontend run build -- --mode native
sh scripts/build-linux.sh --wayland
out="dist/linux/$(go env GOARCH)"
for name in krasis-agent krasis-cli krasis-wayland-pointer krasis-wayland-inject; do install -m755 "$out/$name" "$bin/$name"; done
CGO_ENABLED=1 go build -trimpath -tags desktop,production -o "$bin/krasis" ./cmd/krasis
ln -s ../lib/krasis/krasis "$root/usr/bin/krasis"
ln -s ../lib/krasis/krasis-cli "$root/usr/bin/krasis-cli"
desktop=io.github.krasis.Workspace
install -Dm644 "assets/linux/$desktop.desktop" "$root/usr/share/applications/$desktop.desktop"
install -Dm644 assets/windows/krasis-source.png "$root/usr/share/pixmaps/$desktop.png"
update_deps=
if [ "$arch" = amd64 ]; then
  update_deps=", python3, init-system-helpers"
  for unit in krasis-update.timer krasis-update.service; do
    install -Dm644 "assets/linux/$unit" "$root/usr/lib/systemd/system/$unit"
  done
  for hook in postinst prerm postrm; do
    install -m755 "assets/linux/$hook" "$root/DEBIAN/$hook"
  done
  install -m644 assets/linux/update.py assets/linux/update.conf "$bin/"
  CGO_ENABLED=0 go build -trimpath \
    -ldflags="-X github.com/0disoft/krasis/internal/peerupdate.PackageUpdateChannel=APT" \
    -o "$bin/krasis-agent" ./cmd/krasis-agent
  install -Dm644 assets/linux/ubuntu-preview.gpg "$root/usr/share/keyrings/krasis-ubuntu-preview.gpg"
  install -Dm644 assets/linux/krasis-preview.sources "$root/etc/apt/sources.list.d/krasis-preview.sources"
  install -Dm644 assets/linux/krasis-preview.pref "$root/etc/apt/preferences.d/krasis-preview.pref"
  install -Dm644 assets/linux/51krasis-preview "$root/etc/apt/apt.conf.d/51krasis-preview"
  printf '%s\n' /etc/apt/sources.list.d/krasis-preview.sources /etc/apt/preferences.d/krasis-preview.pref /etc/apt/apt.conf.d/51krasis-preview > "$root/DEBIAN/conffiles"
fi
cat > "$root/DEBIAN/control" <<END
Package: krasis-workspace
Version: ${preview_base}~preview.g$generation-$revision
Architecture: $arch
Section: utils
Priority: optional
Installed-Size: $(du -sk "$root" | cut -f1)
Maintainer: Krasis <noreply@github.com>
Depends: libgtk-4-1, libwebkitgtk-6.0-4, libportal1 (>= 0.8), libei1, libx11-6, libglib2.0-0t64$update_deps
Recommends: packagekit
Description: Krasis desktop workspace and tray for Linux
 Manage paired computers and share input and clipboard with your selected peer.
END
chmod -R go-w "$root"
dpkg-deb --root-owner-group -Zxz -z3 --build "$root" "dist/linux/krasis-workspace-g${generation}${suffix}_${arch}.deb"
