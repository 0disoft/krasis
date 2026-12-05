# Linux 개발 빌드

Linux는 X11 입력 공유와 Wayland 키보드·마우스 송수신을 제공한다. 양쪽 기기 모두 활성 화면 하나를 사용한다.
Windows의 입력·보호 서비스·설치 경로와 기존 mTLS/PIN/리스 프로토콜을 유지한다.
Linux에는 Windows SYSTEM 서비스와 동일한 권한을 부여하지 않는다.

## Ubuntu 관리 화면

Ubuntu Wayland에서는 `krasis-workspace` DEB를 설치한 뒤 앱 목록에서 **Krasis**를 연다. Windows와 같은 Svelte 관리 화면에서 기기 연결·해제, PIN 등록, 클립보드 공유, 화면 배치를 관리한다. 창을 닫으면 트레이에서 **열기**로 다시 표시할 수 있다. **관리 앱 종료**는 실행 중인 에이전트를 유지한다. 기존 사용자의 XDG 데이터와 페어링을 재사용한다. DEB 빌드는 GTK4·WebKitGTK 6.0, libei·libportal 개발 파일이 있는 환경에서 `sh scripts/build-linux-deb.sh`로 실행한다.

## 지원 범위

| 항목 | Linux |
| --- | --- |
| X11 키보드·상대 마우스·버튼·휠 | X11 XTEST로 주입, grab으로 로컬 입력 억제 |
| 좌우 경계 전환·귀환 | 각 PC 활성 모니터 하나, 기존 리스·누름 상태 복구 사용 |
| 키보드 배열 | XKB 물리 키 이름을 기존 Windows set-1 코드로 변환 |
| X11 클립보드 | 명시적으로 켠 peer에 텍스트·PNG 공유; 기존 내용은 켠 것만으로 전송하지 않음 |
| 실행·연결 | CLI, 사용자별 에이전트 자동 시작, XDG 데이터 경로 |
| 잠금·절전·로그아웃 | systemd-logind 감시로 세션 종료·입력 정리 |
| 파일·폴더 클립보드 | Linux 데스크톱 브리지에서 미지원 |
| Windows 보호 입력·로그인 전 입력·peer 자동 업데이트 | Linux 빌드에서 미지원 |
| Wayland 마우스 송신 (개발 빌드) | Ubuntu 마우스를 Windows 11 일반 데스크톱에서 사용. 상대 이동, 버튼 5개, 가로·세로 휠, 화면 경계로 귀환 |
| Wayland 키보드 송신 | 포인터가 Windows로 넘어간 동안 물리 키와 단축키 전달 |
| Wayland 클립보드 | 선택한 기기와 새 UTF-8 텍스트·PNG 공유. GNOME의 별도 클립보드 승인 필요 |
| Wayland 입력 수신 (g583 개발 빌드) | 페어링된 기기의 포인터·키보드 제어를 허용하고 Ubuntu가 승인한 세션. 화면 공유 권한은 요청하지 않음 |

## Ubuntu Wayland 왼쪽 · Windows 11 오른쪽

기존 페어링을 사용하려면 Ubuntu에서 연결을 해제한 뒤 설정의 **상대 기기의 입력**에서
선택한 Windows 기기의 제어를 허용한다. 다시 연결할 때 Ubuntu의 입력 캡처 및 원격
키보드·마우스 권한을 승인한다. 원격 입력 권한을 거절해도 승인된 Ubuntu 송신은
사용할 수 있다. Windows 노트북의 터치패드를 왼쪽 경계로 밀어 Ubuntu로 진입한다.
네트워크 재연결 중에는 화면 경계 캡처를 잠시 해제하고 기존 포털 세션을 유지한다.
Ubuntu에서 권한을 철회하거나 화면 구성이 바뀌면 해당 세션을 종료한다.
g584부터 양쪽 기기의 화면 모서리 바로 옆에서는 새 입력 전환을 시작하지 않는다.
이미 다른 기기로 넘어간 포인터는 화면 경계로 돌아올 수 있다.


Ubuntu에서 연결을 시작하면 Krasis가 데스크톱의 InputCapture 포털에 키보드·포인터 권한을 요청한다.
권한 대화상자가 뜨면 직접 승인한다. 창이 안 뜨거나 권한을 거부하면 연결 상태를 확인한다.
입력 캡처 또는 원격 입력 권한의 승인 시간이 지나면 **권한 다시 요청**으로 같은 페어링에
새 승인 창을 열 수 있다. 앱이나 에이전트를 다시 시작할 필요는 없다.
g586 실험 빌드는 포털이 보존을 승인한 입력 권한만 다음 실행에서 복원한다.
InputCapture v1과 이전 libportal에서는 기존 승인 창을 사용한다.
연결한 뒤 Ubuntu 화면 오른쪽으로 마우스를 밀면 Windows로 넘어간다. Windows에서 안쪽으로
이동한 뒤 왼쪽 경계를 넘으면 Ubuntu로 돌아온다. 키보드 입력은 포인터가 있는 쪽으로 전달된다.
Ubuntu 터미널에서 `./krasis-cli disconnect`로도 마우스를 돌려받을 수 있다.
처음 실제로 전환할 때는 기존 Deskflow의 연결을 잠시 끊어 같은 화면 경계를 두 앱이 동시에 잡지 않게 한다.

Ubuntu GNOME Wayland에서 포인터 권한 승인, 1920×1080 화면의 오른쪽 경계 등록,
에이전트의 `LOCAL` 상태를 확인했다. 격리된 두 세션에서는 이동·클릭·휠·귀환을
확인했다. 2026년 12월 3일, 같은 Wi-Fi에서 PIN으로 등록한 Ubuntu Wayland(왼쪽)와 Windows 11(오른쪽) 노트북으로 사용자가 직접 마우스 진입, 클릭·휠 스크롤, Ubuntu 복귀를 확인했다. 왕복 후 Ubuntu 에이전트의 연결 상태는 `CONNECTED`, 재연결 정보는 `SAVED`였다.

1. Windows 11에서는 Wi-Fi용 ZIP을 새 폴더에 모두 풀고 `krasis.exe`를 더블클릭한다. 구버전 에이전트를 직접 실행해 둔 경우 그 콘솔 창을 먼저 닫는다. 관리 화면이 같은 폴더의 에이전트를 시작한다.
2. Ubuntu에서는 배포 압축을 사용자 소유 폴더에 모두 풀고 `krasis-pair`를 실행한 뒤 **PIN 만들기**를 누른다. 이 화면은 Zenity를 사용한다. 마우스를 보내는 Ubuntu는 상대의 입력 제어를 허용하지 않는다.
3. Windows에서 **주변 기기 찾기**를 누르고 Ubuntu 기기를 선택한 뒤 화면의 6자리 PIN을 입력하고 **PIN으로 등록**을 누른다. 두 노트북에서 연결이 시작되고 Ubuntu가 요청하면 키보드·포인터 캡처를 승인한다.
4. PIN은 2분간 유효하다. 한 번 등록한 뒤에는 Ubuntu에서 저장된 기기를 선택해 다시 연결할 수 있다. Windows 에이전트도 실행 중이어야 한다. 같은 Wi-Fi에서 기기 간 통신과 로컬 UDP 브로드캐스트가 허용되어야 검색된다.

클립보드는 Windows의 Krasis 화면에서 Ubuntu 기기를 선택해 켠다. Ubuntu에서는 연결 중에 **Krasis → 클립보드 공유 설정 → 공유 켜기**를 선택하고 데스크톱 권한 창에서 클립보드를 허용한다. 권한을 거부하거나 세션을 닫았다면 공유를 껐다 켜서 다시 요청한다. 양쪽에서 켠 뒤 새로 복사한 텍스트 또는 PNG 이미지를 붙여넣는다.

g587 실험 빌드는 RemoteDesktop v2 포털에서 **클립보드만** 승인하고 포털이 기억을 허용한 경우, 사용자의 비공개 Krasis 데이터 디렉터리에 클립보드 전용 복원 토큰을 저장한다. 앱이나 에이전트를 업데이트하면 새 프로세스가 토큰을 한 번 사용하고 포털이 반환한 토큰으로 갱신한다. 포털에서 권한을 철회했거나 저장된 토큰을 사용할 수 없으면 기존 시스템 승인 흐름을 따른다. 공유를 켠 페어링 상대만 기존처럼 클립보드를 공유할 수 있으며 입력·화면 공유 권한은 요청하지 않는다. 기본 GNOME 51에서 클립보드 단독 승인이나 보존이 막히는 경우는 앱 업데이트만으로 해결되지 않는다. 제품 설치본은 시스템 포털을 수정하지 않는다.

Wayland를 포함해 소스에서 빌드하려면 C 컴파일러, pkg-config, libportal의 InputCapture API,
libei 및 GLib/GIO 개발 파일이 있는 **빌드 환경**에서 `sh scripts/build-linux.sh --wayland`를 실행한다.
화면 구성이 바뀌거나 포털 권한이 철회되면 현재 캡처가 종료된다. 새 화면 구성에서 다시 연결한다.

## X11 환경

필수 조건: Go 모듈에 지정된 도구 체인, Linux kernel 5.6 이상(`openat2`),
systemd-logind, 로컬 X11 세션, XTEST·XFIXES 4 이상·XKB 확장, 활성 모니터 하나.
최소 화면 크기는 3×3, 각 축 최대 32767픽셀이다. 루트 실행이나 `/dev/input`,
`/dev/uinput` 권한은 요구하지 않는다. 현재 사용자의 `DISPLAY`와 `XAUTHORITY`를 사용하며
`xhost +`로 접근 제어를 해제하지 않는다. 세션/화면이 바뀌면 다시 시작해야 한다.

## 빌드·시작

```sh
sh scripts/build-linux.sh
cd dist/linux/$(go env GOARCH)
./krasis-cli start
./krasis-cli --json doctor
```

네 실행 파일은 같은 디렉터리에 둔다. `start`/`listen`은 같은 사용자 에이전트를
준비하며, `connect`, `pair listen`/`pair dial`은 필요할 때 자동으로 준비한다.
데이터는 `$XDG_DATA_HOME/Krasis`, 미설정이면 `$HOME/.local/share/Krasis`에 둔다.
같은 UID의 두 에이전트가 다른 HOME으로 단일 인스턴스 잠금을 우회할 수 없다.

PIN 등록과 명시적 양방향 입력 승인은 기존 [CLI 계약](cli/command-contract.md)을 따른다.
등록 후 각 PC에서 상대 주소와 **자신이 나가는 경계**를 설정한다. 예를 들어
Linux가 오른쪽이면 왼쪽 Windows의 상대 경계는 RIGHT, Linux의 상대 경계는 LEFT다.

```sh
./krasis-cli connection set OTHER OTHER_IP:PORT LEFT
./krasis-cli connect OTHER
./krasis-cli clipboard on OTHER
```

X11 클립보드 브리지는 Linux 에이전트가 자동 실행한다. `krasis-clipboard`는 독립
진단 실행용이며, 에이전트 브리지와 동시에 같은 세션에서 실행하지 않는다.
중단은 `disconnect`, 에이전트 종료는 `safe-stop`을 사용한다. 원격 입력 중
Ctrl+Alt+Shift+F12는 로컬 귀환을 요청하며, 대상에 남은 누름 상태는 기존 복구 경로가 해제한다.

## 로그인 이후 자동 복귀 (선택)

기본 에이전트는 잠금·절전·로그아웃 때 종료한다. g584부터 Ubuntu DEB의 관리 앱이
창이나 트레이에서 동작하면 잠금 해제·절전 재개 뒤 에이전트와 저장된 연결을 복구한다.
Wayland 권한 세션까지 종료된 경우 Ubuntu의 시스템 창에서 다시 허용해야 한다.
로그인한 X11 세션에서
`krasis-cli watch`를 별도로 실행하면 잠금 해제·절전 재개 뒤 에이전트와 저장된
연결을 복원한다. 먼저 PIN 등록과 `connection set`, 최초 연결을 완료해야 한다.
감시 프로세스는 사용자별 하나이며 agent의 단일 인스턴스 잠금과 별개다.

```sh
./krasis-cli watch
```

재부팅 후에도 사용하려면 데스크톱의 시작 프로그램에 이 명령을 등록한다.
예를 들어 `~/.config/autostart/krasis-watch.desktop`에 다음을 저장한다.
`Exec`는 같은 디렉터리의 신뢰된 agent를 실행할 수 있는 설치 경로로 바꾼다.

```ini
[Desktop Entry]
Type=Application
Name=Krasis session watch
Exec=/absolute/install/path/krasis-cli watch
Terminal=false
```

로그인 전에는 실행하지 않으며, 기본 자동 시작 설정을 변경하지 않는다.
감시는 systemd-logind가 현재 UID의 세션을 활성·잠금 해제 상태로 확인하고
절전·종료 준비가 아닌 경우에만 동작한다. 버스/상태 조회 실패 시 대기한다.
그래픽 로그인 세션의 `DBUS_SESSION_BUS_ADDRESS`도 필요하다. 현재 UID가 소유한
Unix 세션 버스에서 Xfce·freedesktop·GNOME ScreenSaver API 중 실행 중인 서비스를
확인한다. `GetActive`가 true이면 `LockedHint`가 false여도 입력·자동 복귀를 막는다.
화면 보호기의 단순 활성화도 보수적으로 잠금으로 취급한다. 서비스 부재·교체,
버스 단절·조회 오류도 안전하다고 추정하지 않는다. TCP나 복수 버스 주소는 거부한다.
GUI 세션 버스를 상속한 메인 에이전트도 같은 감시를 유지한다. 버스가 없는 전용
headless X11/PAM 실행은 기존 logind 감시를 유지하지만 `watch`에는 사용할 수 없다.
저장된 alias와 fingerprint가 현재 신뢰 목록과 일치해야 자동 연결하며,
`disconnect`의 수동 중지, `safe-stop`의 복구 일시 중지, 신뢰 철회를 우회하지 않는다.
정상 확인 간격은 2초이며 실패 시 최대 10초까지 간격을 늘린다.

## 검증과 한계

원격 CI는 기존 Windows 작업과 별도로 `ubuntu-24.04` 작업 하나를 실행한다.
Ubuntu 26.04 러너에서는 Ubuntu 아카이브에서 X11 의존성을 설치할 때
이미 설치된 패키지의 다운그레이드가 필요해 APT가 설치를 중단했다.
Go 도구 체인은 Windows와 같은 `scripts/runtime/stw-retake.json`에서 선택하며,
Linux 전체 패키지 테스트·`go vet`·배포용 번들 빌드를 검사한다.
`bash scripts/test-linux-x11.sh`는 인증 쿠키가 필요한 Xvfb 두 개를 띄워
입력·클립보드 race 검사와 fixture 프로세스 사이의 인증·경계 왕복을 검증한다.
기존 디스플레이가 있으면 실패하며, 종료·취소 시 서버와 임시 인증 파일을 정리한다.
기본 번호는 `:91`, `:92`이고 `KRASIS_X11_DISPLAY_BASE`로 변경할 수 있다.
CI는 전용 사용자 두 개를 새로 만들고 실제 PAM/logind 세션의 에이전트도 검증한다.
호스트의 로그인 설정을 바꾸는 대신 전용 `krasis-ci` PAM 프로파일을 만들며,
`pam_systemd`가 `Type=x11`, `Class=user`로 등록했는지 실제 logind 속성도 검사한다.
프로파일의 인증 단계는 `pam_deny`를 유지하고 root의 테스트 유닛 생성에만 사용한다.
Linux 복구 자식은 SIGTERM·SIGHUP·SIGINT에 먼저 종료되지 않고 부모 파이프의
EOF까지 저널을 유지한다. 부모가 아직 입력을 보낼 수 있는 동안에는 신호만 보고
해제를 시작하지 않는다. EOF 뒤 해제는 기존 2초 복구 예산을 사용한다.
SIGKILL로 부모와 복구 자식이 함께 제거되는 경우까지 보장하지는 않는다.
X11 요청 취소로 닫힌 소켓을 정리할 때는 소유 연결을 닫아 grab·커서 자원 해제를
확인한 뒤 정상 취소로 처리한다. 취소·소켓 종료 외의 네이티브 오류나 정리 시간
초과가 함께 있으면 그대로 실패를 보고한다. 활성·비활성 캡처의 닫힌 소유자 복구와
오류 조합을 별도 회귀 테스트로 검사한다.
각 UID에는 자기 디스플레이의 X11 인증 쿠키만 개인 디렉터리로 전달한다.
`TestLinuxX11ActualCLIInteroperability`는 실제 에이전트 연결을,
`TestLinuxX11ActualLifecycle`는 출발지·수신지 각각의 Lock 요청·LockedHint 변경·
세션 종료를 검사한다. 물리 소스의 키·버튼은 계속 누른 상태로 두어,
일반적인 key-up 전달이 복구 성공으로 오인되지 않도록 한다.
위험 세션의 API 종료, 원격 누름·grab 해제, 같은 신원·신뢰 데이터로 새 PAM 세션에서
재연결하는 것까지 확인한다. CI는 기존 사용자를 재사용하지 않으며,
테스트에 지정한 UID의 PAM 세션만 조작한다.

로컬에서 전용 사용자 두 개를 별도로 준비한 뒤 다음처럼 실행할 수 있다.
`sudo -n`, 실제 systemd-logind, Xvfb·xauth·busctl, 별도로 준비한 그래픽 테스트용
PAM 프로파일이 필요하다. CI의 프로파일 내용은 워크플로에서 확인할 수 있다.

```sh
KRASIS_X11_ACTUAL_LIFECYCLE=1 \
KRASIS_X11_TEST_LOCAL_USER=DEDICATED_A \
KRASIS_X11_TEST_PEER_USER=DEDICATED_B \
KRASIS_X11_TEST_PAM_SERVICE=krasis-ci \
bash scripts/test-linux-x11.sh
```

`KRASIS_X11_TEST_SCOPE=logind`는 실제 세션 테스트만 실행한다. CI는 기본 `all`로
입력·클립보드 검사도 유지한다. 이 검사는 실제 화면 잠금 UI·시스템 절전·전원 종료나
물리 기기 검증을 대체하지 않는다.

2026-11-11에 Debian 13 가상 머신과 격리된 Xvfb 두 개에서 다음을 확인했다.

- 실제 에이전트·CLI를 서로 다른 두 UID와 PAM/logind 세션에서 실행하고,
  PIN 등록·mTLS 연결·경계 진입·상대 이동·키·버튼·양방향 휠·귀환을 확인했다.
  키와 버튼을 누른 채 연결을 종료한 뒤 해제되는 것과 양쪽 `LOCAL` 복귀도 확인했다.
- Linux 파일 보안·실행·CLI·세션 감시·peer 테스트와 입력·클립보드 race 검사,
  Linux/Windows 관련 패키지의 `go vet`, Windows 입력·agent·CLI 회귀 테스트를 통과했다.
- 네 Linux 명령을 CGO 없이 빌드하고 `krasis-linux-amd64.tar.gz`로 묶었다.

위 Xvfb 검사는 물리 Windows↔Linux 조합이나 실제 window manager의 팝업/grab
경합을 검증하지 않는다. 별도의 Debian 데스크톱 VM에서 실제 잠금 UI·PAM 인증,
S3 deep 절전·재개, 재부팅 후 그래픽 로그인과 자동 재연결을 확인했다.
환경·발견한 결함·재현 절차·한계는 [VM 검증 기록](validation/linux-desktop-vm-2026-11-11.md)에 있다.
물리 기기 절전·전원 손실·Wayland 검증은 포함하지 않는다.

일반 단위 테스트는 입력을 만들지 않는다. 다음 smoke는 **격리된 Xvfb**에서만
실행한다. 실제 작업 중인 X11 화면에 적용하면 키·마우스가 움직인다.

```sh
DISPLAY=:91 KRASIS_X11_TEST=1 go test -race -count=1 ./internal/x11desktop ./internal/wininput
DISPLAY=:91 KRASIS_X11_TEST=1 go test -count=1 -timeout=3m ./internal/residentagent -run '^TestLinuxX11CLIInteroperability$' -v
```

Xvfb 검증은 실제 compositor·로그인 화면·물리 장비 조합의 검증을 대체하지 않는다.
Linux 포인터 감시는 4ms 주기로 경계 위치를 확인한다. 지원하지 않는 물리 키,
키맵/화면 변경, grab 충돌, X 서버 통신 실패는 조용히 무시하거나 재주입하지 않고
기존 세션 실패·정리 경로로 전달한다. 파일 접근은 dirfd와 `openat2`를 사용하며,
커널 지원이 없으면 경로 기반 대체 구현으로 보안을 낮추지 않는다.

## Ubuntu amd64 자동 업데이트

g576부터 DEB가 패키지 전용 서명 키, APT 저장소와 unattended-upgrades의 허용 배포처를 등록한다. Ubuntu의 기존 자동 업데이트 일정에 따라 krasis-workspace가 설치된다. 이 버전부터 실행 중인 관리 창은 설치 파일 변경을 확인하고 연결이 종료된 뒤 새 버전으로 다시 열린다. 에이전트 변경 시에는 기존 기기 연결과 페어링 작업이 끝난 뒤 갱신을 요청한다.

관리 화면의 **기기 업데이트**에는 두 기기에서 보고한 실행 버전이 표시된다. Windows는 Windows 피드를, Ubuntu는 APT를 사용한다. **진단**에서 로그 수집 상태와 로컬 진단 폴더를 확인할 수 있다.

배포 담당자는 세대를 올려 소스를 커밋한 뒤 `scripts/build-linux-deb.sh`와 `scripts/publish-ubuntu-preview.sh`를 순서대로 실행한다. 후자는 Ubuntu 아카이브 개인 키를 가진 빌드 호스트에서만 실행한다. 새 DEB와 Packages 인덱스를 게시한 뒤 InRelease를 교체한다. 기존 공개 DEB는 같은 이름으로 교체할 수 없다.
