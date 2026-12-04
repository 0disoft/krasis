#!/bin/sh
set -eu

# Linux Go commands build without CGO. The optional portal helper uses C.
umask 022
cd "$(dirname "$0")/.."
if [ "$(uname -s)" != Linux ]; then
  echo 'Run this script on Linux.' >&2
  exit 2
fi
case "${1:-}" in
  "") with_wayland=false ;;
  --wayland) with_wayland=true ;;
  *) echo "Usage: sh scripts/build-linux.sh [--wayland]" >&2; exit 2 ;;
esac
arch=$(go env GOARCH)
out="dist/linux/$arch"
mkdir -p "$out"
export CGO_ENABLED=0
for name in krasis krasis-cli krasis-agent krasis-clipboard; do
  go build -trimpath -o "$out/$name" "./cmd/$name"
done
set -- krasis krasis-cli krasis-agent krasis-clipboard README.md
if "$with_wayland"; then
  # Standard toolchain flag lists can point at a build-only sysroot.
  cflags=${WAYLAND_CFLAGS:-$(pkg-config --cflags libportal libei-1.0 gio-unix-2.0)}
  libs=${WAYLAND_LIBS:-$(pkg-config --libs libportal libei-1.0 gio-unix-2.0)}
  ${CC:-cc} -std=c11 -O2 -Wall -Wextra -Wno-unused-parameter $cflags \
    native/wayland/pointer.c $libs -lm -o "$out/krasis-wayland-pointer"
  ${CC:-cc} -std=c11 -O2 -Wall -Wextra -Wno-unused-parameter $cflags \
    native/wayland/inject.c $libs -o "$out/krasis-wayland-inject"
  go build -trimpath -o "$out/krasis-pair" ./cmd/krasis-pair
  set -- "$@" krasis-wayland-pointer krasis-wayland-inject krasis-pair
fi
cp docs/linux.md "$out/README.md"
# The resident validates the bundle directory and executable modes before launch.
chmod go-w "$out"
for name in "$@"; do chmod go-w "$out/$name"; done
tar -czf "dist/linux/krasis-linux-$arch.tar.gz" -C "$out" \
  "$@"
sha256sum "dist/linux/krasis-linux-$arch.tar.gz"
