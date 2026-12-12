#!/bin/sh
# Isolated fake asset store. No GitHub credentials or publishing required.
set -eu
publisher=$(realpath "$(dirname "$0")/publish-channel.sh")
root=$(mktemp -d)
trap 'rm -rf -- "$root"' EXIT
cd "$root"
export PATH="$root:$PATH" store="$root/assets"
mkdir assets
cat > gh <<'SH'
#!/bin/sh
set -eu
case "$2" in
 view) ls "$store" ;;
 download) cp "$store/$7" "$9/$7" ;;
 upload)
   name=$(basename "$4")
   cp "$4" "$store/$name"
   if [ "$4" = "$name" ] && [ "$name" = "${fail:-}" ]; then
     case "$mode" in lost) exit 1 ;; corrupt) echo corrupt > "$store/$name" ;; esac
   fi ;;
 delete-asset) rm "$store/$4" ;;
 *) exit 2 ;;
esac
SH
chmod +x gh
for tag in wifi-preview-feed ubuntu-preview-apt; do
 case "$tag" in
  wifi-preview-feed) names=latest.json; echo old > previous.json ;;
  *) names='Packages Packages.gz InRelease' ;;
 esac
 for file in $names; do echo old > "assets/$file"; echo new > "$file"; done
 for name in $names; do
  for mode in lost corrupt; do
   if fail=$name mode=$mode sh "$publisher" "$tag"; then exit 1; fi
   for file in $names; do test "$(cat "assets/$file")" = old; done
  done
 done
 sh "$publisher" "$tag"
 for file in $names; do test "$(cat "assets/$file")" = new; done
done
