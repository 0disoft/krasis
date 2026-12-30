#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
work=$(mktemp -d)
trap 'rm -r -- "$work"' EXIT
export PATH="$work:$PATH" work
cat > "$work/krasis-cli" <<'STUB'
#!/usr/bin/env bash
set -eu
echo "$1 $2" >> "$work/calls"
case "$1 $2" in
  'status --json')
    state=$(cat "$work/state")
    echo "{\"state\":\"$state\",\"peerAlias\":\"peer\",\"resumeState\":\"SAVED\"}" ;;
  'update status') echo "{\"peerAlias\":\"peer\",\"peerState\":\"$online\",\"transferState\":\"IDLE\"}" ;;
  'diagnostics collect') echo '{"state":"RECEIVED"}' ;;
  'app open')
    echo "$after_open" > "$work/state"
    echo "{\"peerAlias\":\"peer\",\"code\":\"$receipt\"}" ;;
  'app connect')
    echo "$after_connect" > "$work/state"
    echo '{"peerAlias":"peer","code":"connected"}' ;;
  *) exit 2 ;;
esac
STUB
chmod +x "$work/krasis-cli"

check() {
  echo "$1" > "$work/state"
  : > "$work/calls"
  local rc=0
  scripts/recover-peer.sh || rc=$?
  [[ $rc == "$2" ]]
  [[ $(awk '/^app /{print $2}' "$work/calls" | paste -sd,) == "$3" ]]
}
export receipt=window_ready online=ONLINE after_open=CONNECTING after_connect=CONNECTED
check CONNECTED 0 ''
check LOCAL 1 ''
online=STALE check RECONNECTING 1 ''
receipt=window_unconfirmed check CONNECTING 1 open
after_open=LOCAL check CONNECTING 1 open
after_open=CONNECTED check CONNECTING 0 open
after_connect=RECONNECTING check CONNECTING 1 open,connect
check RECONNECTING 0 open,connect
