#!/bin/sh
# Compatibility entry point. All packaging and signing now run on GitHub.
set -eu
cd "$(dirname "$0")/.."
test -z "$(git status --porcelain)"
test "$(git rev-parse HEAD)" = "$(gh api repos/0disoft/krasis/commits/main --jq .sha)"
generation=$(sed -n 's/^const AgentGeneration = //p' internal/localapi/runtime.go)
test -s "docs/releases/wifi-g$generation.md"
gh workflow run wifi-preview.yml -R 0disoft/krasis --ref main -f generation="$generation"
