#!/bin/sh
# Portable x64 control window and its matching local agent.
set -eu
cd "$(dirname "$0")/.."
out="$PWD/dist/windows"
mkdir -p "$out"
stage=$(mktemp -d "$out/.wifi-XXXXXXXX")
trap 'rm -rf -- "$stage"' EXIT
npm --prefix frontend ci --no-audit --no-fund
npm --prefix frontend run build -- --mode native
export GOOS=windows GOARCH=amd64 CGO_ENABLED=0
go build -trimpath -tags desktop,production -ldflags="-s -w -H=windowsgui" -o "$stage/krasis.exe" ./cmd/krasis
go build -trimpath -ldflags="-s -w -H=windowsgui" -o "$stage/krasis-agent.exe" ./cmd/krasis-agent
go build -trimpath -ldflags="-s -w" -o "$stage/krasis-cli.exe" ./cmd/krasis-cli
cp docs/linux.md "$stage/README.md"
cd "$stage"
sha256sum krasis.exe krasis-agent.exe krasis-cli.exe > SHA256SUMS.txt
zip -q package.zip krasis.exe krasis-agent.exe krasis-cli.exe SHA256SUMS.txt README.md
mv package.zip "$out/krasis-wifi-windows-x64.zip"
