#!/bin/sh
# Run in the staging directory after verifying the immutable payload.
# The last asset is the channel entry point (InRelease or latest.json).
set -eu
repo=0disoft/krasis
tag=$1
case "$tag" in
  wifi-preview-feed) set -- latest.json ;;
  ubuntu-preview-apt) set -- Packages Packages.gz InRelease ;;
  *) exit 2 ;;
esac
backup=$(mktemp -d)
mkdir "$backup/old" "$backup/readback"
changed=
restore() {
  rc=$?
  trap - EXIT
  trap '' INT TERM HUP
  if [ "$rc" -ne 0 ] && [ -n "$changed" ]; then
    echo "Publication failed. Restoring $tag." >&2
    failed=
    for name in "$@"; do
      case " $changed " in *" $name "*) ;; *) continue ;; esac
      if [ -f "$backup/old/$name" ]; then
        gh release upload "$tag" "$backup/old/$name" -R "$repo" --clobber || failed=yes
        gh release download "$tag" -R "$repo" -p "$name" -D "$backup/readback" --clobber &&
          cmp "$backup/old/$name" "$backup/readback/$name" || failed=yes
      else
        gh release delete-asset "$tag" "$name" -R "$repo" --yes || failed=yes
      fi
    done
    if [ -n "$failed" ]; then
      echo "Channel rollback unconfirmed. Backup retained at $backup" >&2
      exit 1
    fi
  fi
  rm -rf -- "$backup"
  exit "$rc"
}
trap 'restore "$@"' EXIT
trap 'exit 1' INT TERM HUP
gh release view "$tag" -R "$repo" --json assets --jq '.assets[].name' > "$backup/assets"
for name in "$@"; do
  test -s "$name"
  if grep -Fxq "$name" "$backup/assets"; then
    gh release download "$tag" -R "$repo" -p "$name" -D "$backup/old"
    test -s "$backup/old/$name"
  fi
done
# Refuse a feed that changed after the signature and generation check.
if [ "$tag" = wifi-preview-feed ]; then
  if [ -f previous.json ]; then cmp previous.json "$backup/old/latest.json"
  else test ! -e "$backup/old/latest.json"; fi
elif [ -n "${KRASIS_PREVIOUS_INRELEASE:-}" ]; then
  cmp "$KRASIS_PREVIOUS_INRELEASE" "$backup/old/InRelease"
fi
for name in "$@"; do
  changed="$changed $name"
  gh release upload "$tag" "$name" -R "$repo" --clobber
  gh release download "$tag" -R "$repo" -p "$name" -D "$backup/readback"
  cmp "$name" "$backup/readback/$name"
done
echo "Verified automatic channel $tag"
