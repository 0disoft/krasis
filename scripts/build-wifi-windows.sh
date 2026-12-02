#!/bin/sh
# Portable x64 control window and its matching local agent.
set -eu
cd "$(dirname "$0")/.."
out="$PWD/dist/windows"
mkdir -p "$out"
stage=$(mktemp -d "$out/.wifi-XXXXXXXX")
trap 'rm -rf -- "$stage"' EXIT
export GOOS=windows GOARCH=amd64 CGO_ENABLED=0
go build -trimpath -ldflags=-H=windowsgui -o "$stage/krasis-control.exe" ./cmd/krasis-control
for name in krasis-agent krasis-cli; do
  go build -trimpath -o "$stage/$name.exe" "./cmd/$name"
done
cp docs/linux.md "$stage/README.md"
cd "$stage"
sha256sum krasis-control.exe krasis-agent.exe krasis-cli.exe > SHA256SUMS.txt
zip -q package.zip krasis-control.exe krasis-agent.exe krasis-cli.exe SHA256SUMS.txt README.md
mv package.zip "$out/krasis-wifi-windows-x64.zip"
