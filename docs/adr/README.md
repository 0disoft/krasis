# Architecture Decisions

- Status: Active
- Owner: cherr

## Decision list

- `0001-initial-architecture-boundaries.md`: Separation of resident agent and projection
- `0002-contract-source-of-truth.md`: contract source of truth
- `0003-ordered-peer-transport.md`: Single ordered peer transport and bounded frame
- `0004-phase-0-crash-guard.md`: Phase 0 separate input crash guard and ACK sequence
- `0005-semantic-session-write-order.md`: session semantic order and heartbeat write coordinator
- `0006-persistent-trust-store.md`: durable trust, revocation and atomic local store by peer
- `0007-windows-agent-lifecycle-owner.md`: fail-closed agent owner of Windows sleep·session·display event
- `0008-input-injection-certainty.md`: `SendInput` failure certainty and journal·crash guard rollback
  boundary
- `0009-cursor-entry-compensation.md`: prepare·commit·conditional rollback of cursor entry before grant
- `0010-input-failure-evidence.md`: aggregate evidence of input injection failure certainty and cursor
  rollback results
- `0011-raw-input-mouse-source.md`: Separate roles of raw input mouse source and low-level hook
  suppression
- `0012-one-way-agent-evidence.md`: source/destination aggregation by device and one-way pair evidence
- `0013-hook-owned-wheel-input.md`: hook-owned wheel input with Precision Touchpad
- `0014-source-pipeline-failure-evidence.md`: wheel pipeline stage and stable session failure component
- `0015-return-boundary-hysteresis.md`: destination return hysteresis and discarded source generation
  isolation
- `0016-post-return-input-drain.md`: exact late input drain and retryable owned close error after local
  return
- `0017-untagged-synthesized-wheel-input.md`: Separate Krasis tag and Windows synthesis wheel input
- `0018-dedicated-low-level-hook-thread.md`: Low-level hook dedicated thread separate from raw input
- `0019-wheel-input-surface-diagnostic.md`: Single equipment diagnosis that separates hook/raw input wheel
  surface and hook health
- `0020-post-return-heartbeat-drain.md`: local return after retired inbound heartbeat drain
- `0021-active-session-wheel-surface-evidence.md`: active-session Raw/hook diagnosis evidence maintaining
  hook-owned wheel
- `0022-touchpad-capable-window-surface-diagnostic.md`: Windows 11 Precision Touchpad pointer surface
  foreground diagnostics
- `0023-active-touchpad-window-wheel-owner.md`: restore active outbound touchpad-capable window wheel
  owner and focus
- `0024-control-flow-failure-attribution.md`: aggregate evidence of boundary handoff phase and actual
  session failure origin
- `0025-local-menu-boundary-admission.md`: blocking source-side transition and failure priority of local
  Windows menu loop
- `0026-phase-0-native-launcher.md`: Native launcher outside real-time input path, safe shutdown, accurate
  report copy
- `0027-local-interaction-admission-and-two-phase-entry.md`: Block drag/pressed input and confirm
  destination entry based on commit/abort
- `0028-bounded-foreground-thread-attach-fallback.md`: capture fallback that performs a single retry and
  immediate detach only when the foreground is rejected
- `0029-bounded-focus-restore-thread-attach-fallback.md`: Symmetric fallback that performs a single retry
  and immediate detach only when source focus restoration is rejected
- `0030-degraded-focus-restore-does-not-terminate-session.md`: Failure to restore accurate focus remains
  degraded if capture foreground is placed
- `0031-peer-dispatch-and-input-queue-evidence.md`: peer dispatch, source queue stay and destination input
  disposition evidence
- `0032-live-trust-authorization-and-certificate-validity.md`: Trust reload for each lease and early
  verification of credential validity period
- `0033-hybrid-pre-auth-admission.md`: trusted-private listener and pre-auth admission budget
- `0034-exact-active-lease-management-revocation.md`: Authorized administrative termination of exact
  active lease
- `0035-product-identity-and-mutual-pairing.md`: protected product identity and both confirmation receipt
  pairing
- `0036-resident-agent-and-local-api-ownership.md`: single owner, protected local API and bounded shutdown
- `0037-product-cli-and-local-api-projection.md`: product CLI, local API projection, config and exit code

- `0069-pre-login-connection-owner.md`: Lifetime management basis and step-by-step integration plan for
  pre-login service connection
- `0071-applied-input-peer-progress.md`: Reflects the current inbound input that has been processed
  normally as the basis for survival and excludes expired/failed inputs
- `0072-independent-active-lease-heartbeat.md`: independent exact active-lease heartbeat admission during joined native input
- `0075-input-v4-preview.md`: TEST 입력 규격 4, 단일 조 전환과 복귀
- `0076-motion-range-preview.md`: TEST 이동 경로 대체와 순차 모드 복귀
- `0077-click-confirmation-preview.md`: TEST 이동 대체 뒤 모든 마우스 누름의 위치 확인
- `0078-independent-release-preview.md`: TEST 이동 대기 중 입력 세대 종료와 해제 확인
- `0079-motion-credits-preview.md`: TEST 적용 결과에 따른 미완료 이동 제한
- `0080-motion-path-replacement-preview.md`: TEST 제어권을 유지한 이동 연결 교체
- `0081-motion-address-preview.md`: TEST 양방향 적용 위치를 확인한 이동 주소 전환
- `0082-motion-pause-preview.md`: TEST 정지 중 이동·클릭 취소와 커서 위치 확인 후 재개
- `0083-motion-end-preview.md`: TEST 화면 전환 전 마지막 이동 범위와 경계 높이·해제 확인
- `0084-joint-motion-preview.md`: TEST 두 조 교환 전 네 기기의 이동 적용·취소 범위 공동 확인

For the new crystal, copy `0000-template.md` and add it as the next number. When changing the meaning of a
decision that is already Accepted, do not quietly overwrite the existing document, but record the
substitution relationship and migration impact in the new ADR.
