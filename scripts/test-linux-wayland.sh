#!/bin/sh
set -eu
cd "$(dirname "$0")/.."

temp=$(mktemp -d)
trap 'rm -rf "$temp"' EXIT
cat > "$temp/keyboard.gschema.xml" <<'SCHEMA'
<schemalist>
  <schema id="org.gnome.desktop.peripherals.keyboard" path="/org/gnome/desktop/peripherals/keyboard/">
    <key name="repeat" type="b"><default>true</default></key>
    <key name="delay" type="u"><default>500</default></key>
    <key name="repeat-interval" type="u"><default>30</default></key>
  </schema>
</schemalist>
SCHEMA
glib-compile-schemas --strict "$temp"

cflags=${WAYLAND_CFLAGS:-$(pkg-config --cflags libportal libei-1.0 gio-unix-2.0)}
libs=${WAYLAND_LIBS:-$(pkg-config --libs libportal libei-1.0 gio-unix-2.0)}
for name in pointer-repeat restore-token; do
  ${CC:-cc} -std=c11 -Wall -Wextra -Wno-unused-parameter $cflags \
    "native/wayland/${name}_test.c" $libs -lm -o "$temp/$name"
  GSETTINGS_SCHEMA_DIR="$temp" GSETTINGS_BACKEND=memory "$temp/$name"
done
