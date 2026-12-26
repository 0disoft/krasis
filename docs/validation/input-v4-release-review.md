# Krasis v2.0.0~v2.9.0 입력 전환 최종 검수

일반 배포는 보류한다. `workspace_preview` TEST에서 후속 검증은 가능하다.
최초 로드맵의 기준은 `d9a9cc0d`, 10단계 구현 직후는 `f7633e97`, 검수한
코드는 `e86f4e96`이다. 버전 표기는 설계 단계다. 일반판은 0.9.4 g678,
로컬 프로토콜 1, 런타임 스키마 `krasis.agent.runtime/v1`을 유지한다.
이 문서는 로드맵의 예상 경쟁력 점수를 실제 측정값으로 사용하지 않는다.

## 단계별 대조

판정의 범위는 로컬 자동 시험과 소스 코드다. 경로는 저장소의 `internal/` 기준이다.

| 단계 | 구현 근거와 시험 | 판정 및 제한 |
|---|---|---|
| 1 · 전환 | `appsettings/input_transition.go`의 `previousInput`과 `restoreInput`, `localapi/cutover.go`, `TestInputV4Cutover` | 전환·재개·복귀, 기존 쓰기 거절 통과. 구형 설치판과의 실기기 조합 미검증 |
| 2 · 이동 대체 | `transport/motion_range.go`의 `packMotion`과 `unpackMotion`, `motion_repair.go`의 `repack`, `TestMotionRepairCumulativeSuffix` | 송신 대기와 경로 교체 시 미도착 구간을 최대 64건으로 합친다. 살아 있는 TLS 경로의 선행 데이터가 늦을 때는 순서를 기다리므로 부분 달성 |
| 3 · 클릭 | `transport/click_receipt.go`, `wininput/entry_confirmation.go`의 `VerifyClickPosition`, `TestClickReceiptRangeAndReplay` | 합의한 방향에서 매 누름의 선행 위치와 범위를 검사한다. Wayland 수신 측의 실제 좌표 확인은 지원하지 않는다 |
| 4 · 회수 | `residentagent/workspace_release.go`의 `releaseLane.guard`, `TestMotionStalledRelease`, `TestMotionStalledFault` | 이동 소켓 정체 시 독립 해제 통과. 해제 증거를 잃으면 입력 차단 |
| 5 · 전송 제한 | `transport/motion_credit.go`의 `accept`와 `budget`, `TestMotionCreditLoad` | 중복 응답 거절과 클릭 지연 기준 통과. 이동 적용 간격 목표 미달 |
| 6 · 경로 교체 | `transport/motion_repair.go`의 `replacePath`, `TestMotionPathReplacement` | 이동 연결 단절·첫 이동·연속 이동·키 보유·복구 거절 시험 통과 |
| 7 · 주소 전환 | `transport/motion_address.go`의 `switchAddress`, `appsettings/motion_address.go`, `TestMotionAddress` | 로컬 주소 전환과 실패 시 저장 차단 통과. 실제 네트워크 변경 시 단절 시간 감소 미확인 |
| 8 · 정지와 재개 | `transport/motion_pause.go`, `residentagent/workspace_positions.go`, `TestMotionPause` | 양측 자격과 실제 좌표 확인이 필요하다. 클릭 취소·키 입력·시간 초과·측정 이력 분리 통과 |
| 9 · 경계 전환 | `transport/motion_end.go`의 `FinishReturn`, `residentagent/workspace_edge.go`, `TestHandoffDirect` | 두 PC의 복귀와 모의 다중 화면의 전환을 검증했다. 다중 화면은 별도 내부 실행 경로이며 일반 앱에 연결되지 않았다 |
| 10 · 두 조 교환 | `residentagent/workspace_exchange_motion.go`의 `prepare`, `appsettings/pair_exchange.go`, `TestWorkspaceExchange` | 네 로컬 에이전트에서 같은 거래의 재승인·거절·역교환을 확인했다. 기존 규격 3의 별도 실험이며 규격 4 두 조의 통합 교환은 제공하지 않는다 |

## 검증 결과

- 일반 및 미리보기 전체 Go 빌드·정적 검사·테스트를 통과했다. 테스트가 있는
  패키지는 각각 62개와 63개다. Windows amd64 두 구성 모두 교차 빌드했다.
  입력·전환·교환 관련 5개 패키지의 선택적 경쟁 상태 검사도 통과했다.
- 프런트엔드 계약 검사와 테스트 198개, Linux·Windows 네이티브 화면 빌드를
  통과했다. 별도 프런트엔드 타입 검사 명령은 없다.
- `TestMotionMinorNegotiation`은 10개 단계의 기능 마스크 100쌍을 최초 제안과
  준비 완료 시점에 검사한다. 서로 다른 설치판을 100쌍 실행한 결과는 아니다.
- Ubuntu 업데이트 모의 시험 5개와 빌드 버전 경계값 26건을 확인했다.
  [배포 전 확인](../desktop/auto-update.md) 절차에 따른 실제 중간판 설치와
  복구는 남아 있다.
- 변경된 Go·JS·Svelte 파일에서 미처리 TODO·FIXME와 더미 구현 표시를 찾지
  못했다. 시험용 입력 장치와 일반판의 기능 비활성화 분기는 유지한다.

## 성능 측정

기준 커밋 `4f935e65`의 임시 사본에 `c7f51b47`의
`workspace_credit_test.go`, `workspace_group_test.go`, `workspace_native_test.go`
세 시험 파일만 적용했다. 현재 코드와 같은 `TestMotionCreditLoad`를 독립 실행
파일로 빌드해 실행 순서를 바꾸며 각각 5회 측정했다. 매회 11,520개 이동과
120개 클릭을 검사했다. 시간은 밀리초이며 표는 실행별 p99의 중앙값이다.

| 항목 | v2.3 | 현재 | 판정 |
|---|---:|---:|---|
| 이동 적용 간격 | 11.054 | 9.633 | 12.9% 단축, 목표 20% 미달 |
| 클릭 지연 | 52.137 | 14.905 | 71.4% 단축, 악화 5% 이내 기준 통과 |

현재 실행별 이동 p99는 4.045~27.479ms로 편차가 크다. 재현 환경과 부하에
민감하므로 개선율의 일반화는 보류한다. [이전 시험](../adr/0079-motion-credits-preview.md)도
이동 간격 목표를 달성하지 못했다.

일반 입력 경로는 `scripts/test-load.py`로 유휴, 송·수신 측 빌드와 전송,
수신 측 강제 정체를 각각 2초씩 1회 실행했다. 여섯 경우 모두 끊김이 없었다.
1.35초 정체를 주입한 경우 입력 p95는 1.252초였다. 연결 유지가 입력 지연 해소를
의미하지 않는다. `TestFramedPointerDeliveryLatency` 1만 건은 같은 프로세스의
모의 장치에서 p99 188.654µs였다. 두 측정은 동일한 비교군이 아니다.

## 남은 출시 조건

일반판·기존 TEST·규격 4 순차·대체 모드의 동일 입력과 동일 부하 비교, 실제
Windows와 Ubuntu의 화면 이동·클릭·주소 변경, 중간판과 복귀판 설치 검증이
남았다. 네 기기의 전원 차단과 장시간 연속 사용은 이번 검증 범위에서 제외했다.
망 분리와 종료 증거 소실은 로컬 채널 및 기록으로 재현했다. 단계별 사용 절차는
[ADR 0075~0084](../adr/README.md)에 있다.
