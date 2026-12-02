#!/bin/sh
# Portable x64 control window and its matching local agent.
set -eu
cd "$(dirname "$0")/.."
test -z "$(git status --porcelain)" || { echo 'Commit source before packaging' >&2; exit 1; }
: "${KRASIS_RELEASE_PUBLIC_KEY:?Set the registered Ed25519 public key}"
node -e 'const k=process.env.KRASIS_RELEASE_PUBLIC_KEY;if(Buffer.from(k,"base64").length!==32||Buffer.from(k,"base64").toString("base64")!==k)process.exit(1)'
revision=$(git rev-parse HEAD)
generation=$(sed -n 's/^const AgentGeneration = //p' internal/localapi/runtime.go)
out="$PWD/dist/windows"
mkdir -p "$out"
stage=$(mktemp -d "$out/.wifi-XXXXXXXX")
trap 'rm -rf -- "$stage"' EXIT
npm --prefix frontend ci --no-audit --no-fund
npm --prefix frontend run build -- --mode native
export GOOS=windows GOARCH=amd64 CGO_ENABLED=0
pkg=github.com/0disoft/krasis/internal/releaseupdate
releaseflags="-X=$pkg.Channel=wifi-preview -X=$pkg.PublicKey=$KRASIS_RELEASE_PUBLIC_KEY"
go build -trimpath -tags desktop,production -ldflags="$releaseflags -s -w -H=windowsgui" -o "$stage/krasis.exe" ./cmd/krasis
go build -trimpath -ldflags="$releaseflags -s -w -H=windowsgui" -o "$stage/krasis-agent.exe" ./cmd/krasis-agent
go build -trimpath -ldflags="$releaseflags -s -w" -o "$stage/krasis-cli.exe" ./cmd/krasis-cli
cp docs/linux.md "$stage/START-HERE.md"
node -e 'const [revision,generation]=process.argv.slice(1);console.log(JSON.stringify({revision,generation:Number(generation),platform:"windows/amd64",cgo:false,purpose:"manual-two-pc-smoke",signed:false}))' "$revision" "$generation" > "$stage/BUILD.json"
cat scripts/runtime/GO-LICENSE.txt > "$stage/THIRD-PARTY-NOTICES.txt"
go list -deps -tags desktop,production -f '{{with .Module}}{{.Dir}}{{end}}' ./cmd/krasis ./cmd/krasis-cli ./cmd/krasis-agent | sort -u | while IFS= read -r dir; do
  [ -d "$dir" ] || continue
  for notice in "$dir"/LICENSE* "$dir"/COPYING* "$dir"/NOTICE*; do
    [ -f "$notice" ] || continue
    cat "$notice" >> "$stage/THIRD-PARTY-NOTICES.txt"
    echo >> "$stage/THIRD-PARTY-NOTICES.txt"
  done
done
cd "$stage"
sha256sum krasis.exe krasis-agent.exe krasis-cli.exe BUILD.json START-HERE.md THIRD-PARTY-NOTICES.txt > SHA256SUMS.txt
zip -q package.zip krasis.exe krasis-agent.exe krasis-cli.exe SHA256SUMS.txt BUILD.json START-HERE.md THIRD-PARTY-NOTICES.txt
mv package.zip "$out/krasis-wifi-windows-x64.zip"
