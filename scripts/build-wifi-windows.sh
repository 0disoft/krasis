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
installer_dir="$PWD/cmd/krasis-install"
payload="$installer_dir/payload"
resource="$installer_dir/installer_windows_amd64.syso"
if [ -e "$resource" ] || ! mkdir "$payload"; then
  rmdir "$stage"
  echo 'Existing generated installer files must be cleaned before packaging.' >&2
  exit 1
fi
trap 'rm -rf -- "$stage" "$payload"; rm -f -- "$resource"' EXIT
npm --prefix frontend ci --no-audit --no-fund
npm --prefix frontend run build -- --mode native
export GOOS=windows GOARCH=amd64 CGO_ENABLED=0
pkg=github.com/0disoft/krasis/internal/releaseupdate
releaseflags="-X=$pkg.Channel=wifi-preview -X=$pkg.PublicKey=$KRASIS_RELEASE_PUBLIC_KEY"
go build -trimpath -tags desktop,production -ldflags="$releaseflags -s -w -H=windowsgui" -o "$stage/krasis.exe" ./cmd/krasis
go build -trimpath -ldflags="$releaseflags -s -w -H=windowsgui" -o "$stage/krasis-agent.exe" ./cmd/krasis-agent
go build -trimpath -ldflags="$releaseflags -s -w" -o "$stage/krasis-cli.exe" ./cmd/krasis-cli
# The installer embeds the exact agent included in this update bundle.
cp "$stage/krasis-agent.exe" "$payload/krasis-agent.exe"
go build -trimpath -ldflags="-s -w" -o "$payload/krasis-input.exe" ./cmd/krasis-input
node --input-type=module - "$payload" <<'JS'
import { createHash } from 'node:crypto';
import { readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
const directory = process.argv[2];
const digest = name => createHash('sha256').update(readFileSync(join(directory, name))).digest('hex');
writeFileSync(join(directory, 'pins.json'), JSON.stringify({
  agent: digest('krasis-agent.exe'),
  input: digest('krasis-input.exe'),
}));
JS
(
  cd assets/windows
  "${KRASIS_WINDRES:-x86_64-w64-mingw32-windres}" \
    --preprocessor=cc --preprocessor-arg=-E --preprocessor-arg=-xc \
    --preprocessor-arg=-DRC_INVOKED -F pe-x86-64 -O coff \
    -i krasis-install.rc -o "$resource"
)
go build -trimpath -tags inputinstaller -ldflags="-s -w" -o "$stage/krasis-install.exe" ./cmd/krasis-install
node --input-type=module - "$stage" "$payload" <<'JS'
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { verifyExecutableIcon } from './scripts/check-windows-icon.mjs';
const [stage, payload] = process.argv.slice(2);
const installer = readFileSync(join(stage, 'krasis-install.exe'));
verifyExecutableIcon(installer);
for (const file of [
  'assets/windows/krasis-install.manifest',
  join(stage, 'krasis-agent.exe'),
  join(payload, 'krasis-input.exe'),
  join(payload, 'pins.json'),
]) {
  assert.ok(installer.includes(readFileSync(file)), `Installer is missing ${file}`);
}
JS
cp docs/linux.md "$stage/START-HERE.md"
node -e 'const [revision,generation]=process.argv.slice(1);console.log(JSON.stringify({revision,generation:Number(generation),platform:"windows/amd64",cgo:false,purpose:"manual-two-pc-smoke",signed:false}))' "$revision" "$generation" > "$stage/BUILD.json"
cat scripts/runtime/GO-LICENSE.txt > "$stage/THIRD-PARTY-NOTICES.txt"
go list -deps -tags desktop,production -f '{{with .Module}}{{.Dir}}{{end}}' ./cmd/krasis ./cmd/krasis-cli ./cmd/krasis-agent ./cmd/krasis-install ./cmd/krasis-input | sort -u | while IFS= read -r dir; do
  [ -d "$dir" ] || continue
  for notice in "$dir"/LICENSE* "$dir"/COPYING* "$dir"/NOTICE*; do
    [ -f "$notice" ] || continue
    cat "$notice" >> "$stage/THIRD-PARTY-NOTICES.txt"
    echo >> "$stage/THIRD-PARTY-NOTICES.txt"
  done
done
cd "$stage"
sha256sum krasis.exe krasis-agent.exe krasis-cli.exe krasis-install.exe BUILD.json START-HERE.md THIRD-PARTY-NOTICES.txt > SHA256SUMS.txt
zip -q package.zip krasis.exe krasis-agent.exe krasis-cli.exe krasis-install.exe SHA256SUMS.txt BUILD.json START-HERE.md THIRD-PARTY-NOTICES.txt
mv package.zip "$out/krasis-wifi-windows-x64.zip"
