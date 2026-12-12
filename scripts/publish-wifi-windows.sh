#!/bin/sh
# Publish a committed, new generation without pushing its local source history.
set -eu
cd "$(dirname "$0")/.."
repo=0disoft/krasis
generation=$(sed -n 's/^const AgentGeneration = //p' internal/localapi/runtime.go)
revision=$(git rev-parse HEAD)
public_head=$(gh api "repos/$repo/commits/main" --jq .sha)
KRASIS_RELEASE_PUBLIC_KEY=$(gh api "repos/$repo/environments/wifi-preview/variables/KRASIS_RELEASE_PUBLIC_KEY" --jq .value)
export KRASIS_RELEASE_PUBLIC_KEY
sh scripts/build-wifi-windows.sh
archive=dist/windows/krasis-wifi-windows-x64.zip
digest=$(sha256sum "$archive" | cut -d ' ' -f 1)
gh release create "wifi-g$generation" -R "$repo" --prerelease --target "$public_head" \
  --title "Krasis Windows Wi-Fi g$generation" \
  --notes "Portable Windows preview built from local revision $revision. Manual ZIP. The automatic Windows channel advances separately after signature and publication checks." "$archive"
gh workflow run wifi-preview.yml -R "$repo" --ref main -f generation="$generation" -f revision="$revision" -f sha256="$digest"
