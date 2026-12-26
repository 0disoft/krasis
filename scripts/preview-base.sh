#!/bin/sh
set -eu
base=$(node -p 'require("./frontend/package.json").version')
case "$base" in
  0.9.4) ;;
  1.0.0|1.1.0|1.2.0|1.3.0|1.4.0)
    generation=$(sed -n 's/^const AgentGeneration = //p' internal/localapi/runtime.go)
    test "$generation" -gt 678 || exit 2
    ;;
  *) exit 2 ;;
esac
printf '%s\n' "$base"
