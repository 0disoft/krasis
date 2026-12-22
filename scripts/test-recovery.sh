#!/usr/bin/env bash
# Run the same recovery scenarios on Ubuntu and Windows (Git Bash).
set -euo pipefail
cd "$(dirname "$0")/.."
cases=(
  TestRecoveryTargetLoopback
  TestRecoveryTargetLongOutage
  TestNativePathBurstCoalescesAndPollingSurvives
  TestRecoveryTargetAddressChange
  TestHundredSameAdapterAddressMigrations
  TestDiscoveryRecoversWhenFirstProbeIsLost
  TestRecoveryTargetProcessRestart
  TestRecoveryTargetSimultaneousJoin
  TestRecoveryTargetStopDuringBackoff
  TestUpdateUIRecovery
  TestPeerSourceRecoversWhenDestinationProcessIsKilled
  TestPeerDestinationRecoversWhenSourceProcessIsKilled
  TestOrderedStreamCancellationReleasesHeldInputBeforeHeartbeatCanArrive
  TestPeerSessionsRejectStaleInputAfterReconnect
  TestReadinessRevalidatesLayoutAndInputAfterReconnect
  TestRecoveryProgressAndRetry
)
report=$(mktemp)
trap 'rm -f "$report"' EXIT
pattern=$(IFS='|'; echo "${cases[*]}")
go test -p 2 -timeout 2m -count=1 -v -run "^($pattern)$" \
  ./internal/agent ./internal/netobserve ./internal/peer \
  ./internal/peerdiscovery ./internal/residentagent | tee "$report"
# go test exits successfully when a renamed test is no longer selected.
for scenario in "${cases[@]}"; do
  if ! grep -q "^--- PASS: $scenario " "$report"; then
    echo "Missing or skipped recovery scenario: $scenario" >&2
    exit 1
  fi
done
