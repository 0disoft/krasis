#!/usr/bin/env bash
# Run once from the waiting PC. The CLI owns authorization and receipt polling.
set -euo pipefail
if (( $# )); then echo 'usage: scripts/recover-peer.sh' >&2; exit 2; fi

status=$(krasis-cli status --json)
peer=$(jq -er '.peerAlias | select(type=="string" and length>0 and (startswith("-")|not))' <<<"$status") ||
  { echo "저장된 상대 기기를 확인할 수 없어요." >&2; exit 1; }

check_session() {
  local state
  state=$(jq -er --arg peer "$peer" 'select(.peerAlias==$peer) | .state' <<<"$status") ||
    { echo "상대 기기가 바뀌어 중단했어요." >&2; exit 1; }
  case "$state" in
    CONNECTED) echo "$peer 연결됨"; exit 0 ;;
    CONNECTING|RECONNECTING)
      if [[ $(jq -r .resumeState <<<"$status") == SAVED ]]; then return; fi ;;
  esac
  echo "저장된 연결 대기 상태가 아니어서 중단했어요." >&2
  exit 1
}

request() {
  local reply code rc=0
  reply=$(krasis-cli app "$1" "$peer" --json) || rc=$?
  code=$(jq -er --arg peer "$peer" 'select(.peerAlias==$peer) | .code' <<<"$reply") || code=unknown
  echo "$1: $code"
  [[ $rc == 0 && $code == "$2" ]]
}

check_session
if ! krasis-cli update status "$peer" --json | jq -e --arg peer "$peer" '.peerAlias==$peer and .peerState=="ONLINE" and .transferState=="IDLE"' >/dev/null; then
  echo "상대 에이전트가 온라인이고 업데이트 전송이 끝났는지 확인해 주세요." >&2
  exit 1
fi
if ! krasis-cli diagnostics collect "$peer" --json | jq -e '.state=="RECEIVED"' >/dev/null; then
  echo "진단 수집은 확인되지 않았어요. 연결 상태를 다시 확인해요." >&2
fi
status=$(krasis-cli status --json)
check_session
request open window_ready
status=$(krasis-cli status --json)
check_session
request connect connected
status=$(krasis-cli status --json)
check_session
echo "상대가 응답했지만 이 PC는 아직 연결 대기 중이에요." >&2
exit 1
