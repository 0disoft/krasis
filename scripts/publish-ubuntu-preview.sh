#!/bin/sh
# Publish a flat APT repository signed by the Ubuntu preview archive key.
set -eu
cd "$(dirname "$0")/.."
publisher=$PWD/scripts/publish-channel.sh
keyring=$PWD/assets/linux/ubuntu-preview.gpg
repo=0disoft/krasis
tag=ubuntu-preview-apt
preview_base=$(sh scripts/preview-base.sh)
generation=$(sed -n 's/^const AgentGeneration = //p' internal/localapi/runtime.go)
revision=${KRASIS_DEB_REVISION:-1}
case "$revision" in [1-9]|[1-9][0-9]) ;; *) exit 2 ;; esac
suffix=
if [ "$revision" != 1 ]; then suffix="-r$revision"; fi
package="dist/linux/krasis-workspace-g${generation}${suffix}_amd64.deb"
test -f "$package"
test "$(dpkg-deb -f "$package" Package)" = krasis-workspace
test "$(dpkg-deb -f "$package" Architecture)" = amd64
test "$(dpkg-deb -f "$package" Version)" = "${preview_base}~preview.g$generation-$revision"
keydir=${KRASIS_APT_GNUPGHOME:-"$HOME/.local/share/krasis-release-signing/ubuntu-preview"}
exec 9>"$keydir/publish.lock"
flock 9
stage=$(mktemp -d)
trap 'rm -rf -- "$stage"' EXIT
key=$(gpg --batch --show-keys --with-colons assets/linux/ubuntu-preview.gpg | awk -F: '$1=="fpr"{print $10;exit}')
gpg --homedir "$keydir" --batch --list-secret-keys "$key" >/dev/null
name=$(basename "$package")
cp "$package" "$stage/$name"
gh release view "$tag" -R "$repo" --json assets --jq '.assets[].name' > "$stage/current"
previous=$(sed -n -e 's/^krasis-workspace-g\([0-9]*\)_amd64.deb$/\1 1/p' -e 's/^krasis-workspace-g\([0-9]*\)-r\([0-9]*\)_amd64.deb$/\1 \2/p' "$stage/current" | sort -k1,1n -k2,2n | tail -1)
if [ -n "$previous" ]; then
 set -- $previous
 if [ "$1" -gt "$generation" ] || { [ "$1" -eq "$generation" ] && [ "$2" -gt "$revision" ]; }; then
  echo 'A newer package is already published.' >&2
  exit 1
 fi
fi
dpkg-deb -f "$package" > "$stage/Packages"
cd "$stage"
printf 'Filename: %s\nSize: %s\nSHA256: %s\n\n' "$name" "$(stat -c %s "$name")" "$(sha256sum "$name"|cut -d' ' -f1)" >> Packages
gzip -n -c Packages > Packages.gz
{
 echo 'Origin: KrasisUbuntuPreview'
 echo 'Label: KrasisUbuntuPreview'
 echo 'Suite: ubuntu-preview'
 echo 'Codename: ubuntu-preview'
 echo 'Architectures: amd64'
 echo "Date: $(LC_ALL=C date -Ru)"
 echo 'SHA256:'
 for file in Packages Packages.gz; do printf ' %s %s %s\n' "$(sha256sum "$file"|cut -d' ' -f1)" "$(stat -c %s "$file")" "$file"; done
} > Release
gpg --homedir "$keydir" --batch --local-user "$key" --digest-algo SHA256 --clearsign --output InRelease Release
gpgv --keyring "$keyring" --output checked InRelease
cmp Release checked
if grep -Fxq "$name" current; then
 mkdir existing; gh release download "$tag" -R "$repo" -p "$name" -D existing
 cmp "$name" "existing/$name"
else
 gh release upload "$tag" "$name" -R "$repo"
fi
# Re-read the immutable package before switching the APT indexes.
mkdir -p verified
gh release download "$tag" -R "$repo" -p "$name" -D verified
cmp "$name" "verified/$name"
sh "$publisher" "$tag"
