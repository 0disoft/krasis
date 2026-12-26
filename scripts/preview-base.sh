#!/bin/sh
set -eu
base=$(node -p 'require("./frontend/package.json").version')
case "$base" in
  0.9.4|1.0.0) printf '%s\n' "$base" ;;
  *) exit 2 ;;
esac
