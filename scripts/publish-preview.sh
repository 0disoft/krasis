#!/usr/bin/env bash
# Run on a fresh signing runner after the package and CI jobs succeed.
set -euo pipefail
set +x
umask 077
apt_secret=$APT_KEY
win_secret=$PRIVATE_KEY
unset APT_KEY PRIVATE_KEY
[[ "$GEN" =~ ^[1-9][0-9]{0,5}$ && "$REV" =~ ^[0-9a-f]{40}$ ]]
[[ "$PUBLIC_KEY" == "$BUILD_KEY" && "$REV" == "$(git rev-parse HEAD)" ]]
grep -Fx "const AgentGeneration = $GEN" internal/localapi/runtime.go
preview_base=$(sh scripts/preview-base.sh)
tag=wifi-g$GEN
notes=docs/releases/$tag.md
test -s "$notes"
deb=krasis-workspace-g${GEN}_amd64.deb
zip=krasis-wifi-windows-x64.zip
keyring=$PWD/assets/linux/ubuntu-preview.gpg
stage=$PWD/dist/channel
mkdir -p "$stage/old" "$stage/release" dist/linux
check_head() {
  test "$(gh api repos/0disoft/krasis/commits/main --jq .sha)" = "$REV"
}
check_head
(cd dist/preview && sha256sum "$zip" "$deb" | cmp - SHA256SUMS.txt)
unzip -p "dist/preview/$zip" BUILD.json | jq -e --arg rev "$REV" --argjson gen "$GEN" '.revision==$rev and .generation==$gen and .platform=="windows/amd64"'
test "$(dpkg-deb -f "dist/preview/$deb" Version)" = "${preview_base}~preview.g$GEN-1"
cp "dist/preview/$deb" dist/linux/
cp "$stage/old/latest.json" "$stage/previous.json"
(
  cd "$stage/old"
  gpgv --keyring "$keyring" --output ../Release InRelease
  for file in Packages Packages.gz; do
    grep -Fx " $(sha256sum "$file" | cut -d' ' -f1) $(stat -c %s "$file") $file" ../Release
  done
  gzip -dc Packages.gz | cmp - Packages
  dpkg --compare-versions "$(sed -n 's/^Version: //p' Packages)" le "${preview_base}~preview.g$GEN-1"
)
PRIVATE_KEY="$win_secret" node scripts/preview-manifest.mjs
unset win_secret
export KRASIS_APT_GNUPGHOME
KRASIS_APT_GNUPGHOME=$(mktemp -d)
cleanup() {
  gpgconf --homedir "$KRASIS_APT_GNUPGHOME" --kill all || true
  rm -r -- "$KRASIS_APT_GNUPGHOME"
}
trap cleanup EXIT
printf '%s' "$apt_secret" | base64 -d | gpg --batch --quiet --homedir "$KRASIS_APT_GNUPGHOME" --import
unset apt_secret
key=$(gpg --batch --show-keys --with-colons "$keyring" | awk -F: '$1=="fpr"{print $10;exit}')
gpg --homedir "$KRASIS_APT_GNUPGHOME" --batch --pinentry-mode error --local-user "$key" --detach-sign -o "$stage/check.sig" dist/preview/SHA256SUMS.txt
gpgv --keyring "$keyring" "$stage/check.sig" dist/preview/SHA256SUMS.txt

# Reuse only a byte-identical release from this commit on a failed-job rerun.
if ! gh release view "$tag" --json id >/dev/null 2>&1; then
  gh release create "$tag" --prerelease --target "$REV" --title "Krasis Wi-Fi Preview g$GEN" \
    --notes-file "$notes" "dist/preview/$zip" "dist/preview/$deb" dist/preview/SHA256SUMS.txt
fi
test "$(gh api "repos/0disoft/krasis/commits/$tag" --jq .sha)" = "$REV"
gh release view "$tag" --json isPrerelease,isDraft | jq -e '.isPrerelease and (.isDraft|not)'
gh release download "$tag" -D "$stage/release"
cmp dist/preview/SHA256SUMS.txt "$stage/release/SHA256SUMS.txt"
(cd "$stage/release" && sha256sum -c SHA256SUMS.txt)
check_head
(cd "$stage" && sh "$GITHUB_WORKSPACE/scripts/publish-channel.sh" wifi-preview-feed)
# Each publisher restores its own channel. Compensate for an APT failure
# only if the live Windows manifest is still the one we just published.
if ! KRASIS_PREVIOUS_INRELEASE="$stage/old/InRelease" sh scripts/publish-ubuntu-preview.sh; then
  echo '::error::APT publication failed. Restoring the previous Windows feed.'
  cp "$stage/latest.json" "$stage/old/previous.json"
  (cd "$stage/old" && sh "$GITHUB_WORKSPACE/scripts/publish-channel.sh" wifi-preview-feed)
  exit 1
fi
