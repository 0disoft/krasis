# Device updates

This is the implementation reference for development-bundle delivery, signed Windows release updates, and Ubuntu APT updates. For installation instructions, see [Windows and Ubuntu updates](updates-guide.md). The product contract is [the product specification](../product/02-spec.md). Implementation lives in `internal/peerupdate` and the workspace update controllers.

## Paired development bundles

The devices must already be paired. The receiver must separately allow updates from that peer. Input consent does not imply update consent, and the receiver can revoke either one. Use **Send update** in the workspace, or `krasis-cli update send ALIAS`, to send the current distribution folder.

The management channel authenticates both sides with pinned mTLS and rechecks current trust. The receiver verifies the manifest, generation and revision, file list, and SHA-256 digests, then stages the bundle in a new folder. Applying an update safely retires the input session before starting the paired UI and agent. Pairing data and older files are retained. The receiving workspace must be running in a window or tray. If the agent itself is stopped, start it on that PC through the fixed recovery CLI rather than waiting for a remote command.

Since g585, a pause for updating keeps the peer's reconnection intent. When the workspace and agent change, the saved pairing is used to resume. An explicit user disconnect still ends both sides. The status above the monitor cards distinguishes installation on this PC, waiting for the peer, and the device that needs desktop permission.

When a Wayland permission request expires, the affected device offers **Request permission again** for the existing pair. A compatible paired workspace also shows where to request permission again while it has fresh authenticated input status. An older build or missing status falls back to the ordinary connection state. Only the device that needs permission can reopen the system dialog.

`queued` means a request is queued. `DELIVERED` confirms receipt. `UPDATED` means the exact new remote agent build was observed. The first two states do not prove application. `update wait ALIAS ID` follows one request without retransmitting it if confirmation stops. A peer update still applying after five minutes is expired only when its original request ID and peer still own the reservation. The signed release path has a separate three-minute reservation.

When protected input is already installed, a verified replacement bundle can request a matching protected-input upgrade. Windows administrator consent is local to that PC. Canceling lets the user open the ordinary input workspace and request protected input later. A first installation is not an automatic upgrade. An uncertain protected-install result prevents a new agent launch, and its pending result is queried without opening another elevation prompt automatically. An already-running agent of the same generation but a different revision is not replaced solely on that match. A new workspace received by the old window verifies and stages the complete bundle, then waits until input and pairing activity are idle.

From g648 the Windows workspace also checks for a stopped protected input service while in the tray. It starts repair automatically and may ask for Windows administrator approval. After repair it resumes the previous connection only if the same pairing is still trusted and the user has not disconnected. If you cancel or repair fails, use the repair button to try again. A disconnected workspace does not select a peer for you.

## When only one computer is reconnecting

With g650 on both computers, a workspace waiting for a connection can rejoin its saved peer when that peer keeps reporting **Reconnecting** over the authenticated management channel. Krasis normally waits for repeated observations at least five seconds apart and checks the saved identity and input permissions before starting a session. No new pairing is required.

When Windows replaces an active installation, the new agent can rejoin the same saved peer after two fresh observations at least one second apart. See [reconnection timing](address-recovery.md#joining-a-reconnecting-peer-in-g660). Both manual and idle Windows release updates verify the signed archive and pin staged files before pausing input. Idle installation still requires approval from the agent immediately before the pause.

An explicit disconnect, a paused recovery, an expired permission prompt or another active session prevents this automatic start. If the other computer is offline, Krasis has no fresh signal to act on.

## Open a paired workspace

**Open peer app** uses the authenticated management channel to request the last verified Krasis workspace on the paired computer. It works without an active input connection, checks the peer's input-control consent, and does not accept a remote path or arguments. It submits one request, then polls that request ID. A stopped agent cannot respond.

- `launch_accepted` means the launch operation was accepted. `launch_requested` means the launch was requested successfully. Neither confirms that a window is visible.
- `window_ready` requires a verified UI process reporting readiness. On Windows since g478, the launch record and running agent must match both generation and revision. If the record is stale, the local search verifies at most 1,024 fixed 32-character hexadecimal directories under `updates` and launches only a complete matching bundle. The previous window is not used as a fallback when verification fails.
- If the peer does not acknowledge the request within 20 seconds, report `peer_unresponsive` without resending. The result does not establish that the app is stopped. After acceptance, continue checking for readiness for up to one minute from the original request, then report `window_unconfirmed`.
- A remote `busy` is a denial. A local polling conflict (`query_busy`) can be checked again using the same request ID.

The launch path pins the folder and executable metadata against replacement and rechecks authorization immediately before starting the process. Local protected-input repair can still require Windows administrator consent. From g190, peer app launch and `/v2/status` use a separate client, worker, and server gate from file, clipboard, and diagnostic transfers. The UI reports readiness again when shown or when the agent changes. Scheduled local recovery requires an eligible version to have enabled start-at-login on the peer. It cannot start an older, stopped agent remotely.

On Ubuntu the agent and workspace must be the installed, root-owned APT binaries
with the same clean Git revision. Readiness requires a visible, focused window
and a matching process image under the same user. On GNOME Wayland an explicit
peer open re-presents a background window by hiding and showing the same WebView
once. Tray and automatic recovery launches do not use this workaround. If the
desktop declines focus, activate the GNOME notification to bring the window
forward. A background window alone cannot confirm the request. A source checkout cannot respond
as the installed app.

Both platforms automatically advertise retries to the selected peer during a
saved automatic reconnect, including after an agent restart. First-time pairing
and pending permission prompts do not advertise a retry. If the other agent
faulted after connecting, it can wake its local workspace once after six seconds
of continuous authenticated retry observations. The saved peer, inbound control,
recovery settings and retry episode must still match at launch. The workspace
owns recovery and reconnection. Manual stops, revoked trust and emergency
release are respected. This does not start a stopped agent or approve OS prompts.

From an Ubuntu checkout with Krasis and jq installed, run `scripts/recover-peer.sh` once
when a saved connection is waiting and the peer window disappeared after an update.
It requests a sanitized diagnostic collection, opens the paired workspace, waits for
`window_ready` and requests a connection only if still waiting for that peer. It checks
the local connection before reporting success. It does nothing to a connected session
and never repeats an uncertain launch or connection request. If the remote agent
is offline, start Krasis locally on the peer. No scheduled task is installed.

## Windows workspace version reporting

Starting with g653, the Windows desktop host reports its cached update state to the local agent every five seconds even when the window is hidden. Renderer refreshes share the same reporting gate. These reports do not poll the release feed or trigger installation. An agent can remain online after the desktop report expires. The existing 15-second local report lifetime and six-second peer observation limit still apply.

## Windows recovery

Starting with g652, a Windows agent that finds an older registered workspace gives the incoming app 30 seconds to register. If the record remains unchanged and automatic recovery is still enabled, the agent requests one launch of a verified staged workspace matching its generation and revision. The app uses the existing saved connection and checks the recovery token again. A manual stop, a changed recovery token or an updated record cancels the pending request. If verification exceeds 15 seconds before launch, the agent can retry verification once with a one-minute limit. Update and peer-triggered recovery share one automatic Windows launch attempt per agent. The scheduled task still leaves a responding agent alone.

The g652 Start menu launcher also checks the running agent when a launch record exists. If it reports a newer generation, the launcher rechecks the agent instance before opening the matching verified bundle. It does not open the older app if that verification fails. An offline agent can still be started from the registered app.

The fixed recovery path is replaced only after the new agent starts successfully. An unsuccessful update does not displace the last working path. The previous launch record is `launch/previous.json`. Changing the automatic update setting does not change start-at-login. Use `krasis-cli app recovery-status --json` to check registration and the last automatic recovery result.

- g191 reads settings, saved-peer data, and recovery suspension state without requesting directory-delete access. Missing settings use their documented defaults. Reads do not create folders and still enforce size, JSON, ACL, and link checks.
- g192 schedules `krasis.exe --background-recovery` once per minute. It creates no window, tray, or renderer, uses the existing recovery logic and receipts, and only relaunches the last verified app when an agent is not active. The console CLI is unchanged. Migration changes only a previously verified registered path under the current user's ownership and never replaces a task with unexpected binary, arguments, ownership, or privileges.
- g195 records `FAULTED` as `agent_faulted` without forcibly replacing the process. An instance lease without an API reply is `UNKNOWN`.
- g199 keeps the last failure time, code, version, and agent state in the same atomic record as the current state. Success or a user-initiated pause does not erase that failure. Invalid JSON is retained in a numbered `recovery-corrupt-1.json` series, with only the four most recent corrupt files kept and none sent as diagnostics. `historyIncomplete:true` indicates incomplete prior history. Permission, I/O, and retention errors are storage failures, not corrupt JSON. A verified `recovery-pending.json` is saved before preserving a corrupt file, so a later write can finish an interrupted replacement. Reads do not report a pending write as success.

Diagnostics report versions, aggregate state, and failure codes. They do not record input, PINs, clipboard contents, or peer addresses. Physical installation and recovery evidence is tracked separately from permission to publish a release.

## Signed Windows release updates

The standard Windows release channel checks GitHub's `releases/latest/download/latest.json`. The Wi-Fi preview has its own [signed feed](https://github.com/0disoft/krasis/releases/tag/wifi-preview-feed). Both validate the expected channel and an advancing generation. The ZIP checksum is not a substitute for publisher Authenticode signing.

Automatic checks run at startup and hourly by default. **Check for updates** runs a check on demand. Disabling automatic updates stops background checks, downloads, and application. A manual check only reports availability. Starting at g197, defaults apply only if the settings file does not exist. An empty file, `{}`, `null`, or missing required options is an error and does not enable update, startup, or recovery behavior. Consecutive failures retry after one, five, and fifteen minutes before returning to the hourly schedule. A ready bundle is retained even if a later feed check fails.

The feed contains a base64-encoded payload and an Ed25519 signature. The payload binds the generation, commit revision, Windows platform, download URL, size, and SHA-256. The embedded public key authenticates the manifest. Krasis downloads only the pinned GitHub repository's eligible bundles, then uses the existing bundle verification, separate staging, and paired UI/agent replacement.

An active connection permits background download. With compatible agents on both paired devices, a ready signed update may briefly pause an established connection after both desktops report at least one minute without input, the peer's authenticated idle evidence is fresh, and the current session holds no shared input lease. The existing pairing is resumed after replacement. New input, a held shared key or button, pairing work, missing or stale evidence, and older peers defer automatic application. Windows uses session-specific input activity and Ubuntu uses GNOME's compositor idle monitor. The devices exchange only the short-lived readiness flag, not keyboard or pointer activity. A standalone installation can update without a peer. Network or signature failures do not stop the current app. Signed and paired updates share the same apply lock. The app checks the update preference immediately before reserving the update. CLI connection, pairing, and competing updates are refused while it is reserved. A failed launch releases only its own request ID, and an abandoned release reservation expires in three minutes.

On an established Windows session, a supporting launcher starts the verified replacement in a waiting state for both **Disconnect briefly and update now** and automatic idle updates. It pins the UI and agent and precomputes the installer digest before the connection pauses. The digest is reusable only for the same open, write-protected file during this handoff. The installer manifest, expected revision and executable identity are still checked before elevation. The launcher rechecks file activity and peer identity, pauses, and acquires the update reservation before authorizing the replacement through an inherited pipe. Closing the pipe without authorization cancels preparation. Automatic updates still require fresh approval from the agent after preparation. Input resuming during preparation defers the update without pausing the connection. Job-bound launches retain the existing launch sequence. The installed launcher determines this behavior. g690 does not preload, and g691 preloads only manual updates.

Protected-input upgrades prepare the rollback copy and candidate in parallel and verify both before switching services. Before renaming directories, the installer rechecks the active and candidate images concurrently and waits for both checks to finish. Either failure blocks the switch. Local administrator consent remains required. In the replacement's control log, compare `update_parent_exited`, `update_startup_available`, `update_installer_check`, `update_elevation_requested`, `update_installer_launched`, `update_installer_returned`, `update_agent_launch_check` and `update_agent_started` when present. The elevation interval includes ShellExecute processing and user interaction. A returned installer call alone does not indicate success. Agent launch does not imply peer reconnection. After a successful protected-input installation with or without a preloaded handoff, `update_agent_ready` marks the point where the replacement has confirmed the agent. It can then resume the exact trusted peer before UI initialization. If the updater had no active peer, only a saved alias and fingerprint without a manual stop qualify for this early path. The same lifecycle tracks the request through UI startup. An accepted or uncertain dispatch is never repeated. Busy or failed startup stays on the normal recovery path.

Original ZIPs and feeds are stored in the user's private directory. On restart, READY is restored only after checking the signature, ZIP digest, release metadata, and staged files again. From g196, the ZIP name includes its full digest. The app flushes and closes the ZIP before atomically replacing the ready list. A failed new write does not invalidate the previous ready ZIP or list, and an unlisted file cannot be applied. A legacy fixed-name ZIP is checked only when no digest-named ZIP exists, not as a fallback for corruption or permission errors.

Repeated delivery of the same public update reuses its directory. Cleanup preserves the two most recent folders, active product processes, and fixed recovery paths. Public cleanup selects only directories recorded in the signed update history, and skips cleanup if it cannot identify a running process path.

At startup, the g190 agent also checks direct children of `updates` whose names are 32 lowercase hexadecimal characters. It preserves at least the two most recent folders, folders less than 24 hours old, product folders in use in any session, current and previous recovery paths, published folders in release history, and READY, STAGED, or APPLYING folders. It inspects at most 1,024 candidates and never follows links or junctions. It skips removal if network workers have begun or if process or record inspection fails. Failures appear as bounded `cleanup` or `cleanupIncomplete` diagnostics, without paths or raw errors.

The publisher uses the environment's `KRASIS_RELEASE_PUBLIC_KEY` variable and `KRASIS_RELEASE_PRIVATE_KEY` secret. Without the registered key, the app reports that release updates are not configured and does not run the ZIP. The regular release workflow uses a selected existing generation tag and `scripts/sign-release.mjs`. The [Wi-Fi preview workflow](../../.github/workflows/wifi-preview.yml) builds both preview packages on GitHub and signs their update metadata for the selected main generation. A normal push does not itself publish either release.

## Ubuntu APT

On Windows and Ubuntu, open **Updates → Check for updates**. The same dialog shows version details, progress and installation controls. Windows keeps the automatic update preference under **More → Settings → App**. On Ubuntu this refreshes APT metadata through PackageKit and reports the result without installing packages or requesting a disconnect. Ubuntu may request authorization to refresh its index. Select **Update now** to install an available version explicitly. Scheduled updates remain independent.

On the signed Ubuntu amd64 preview, **Device updates → Update now** refreshes APT metadata through PackageKit and installs `krasis-workspace`. The installation simulation must affect only that package. Rebuilds of a generation use a new Debian package revision. System authentication belongs to Ubuntu. The normal Ubuntu scheduled update mechanism can also install the package.

The amd64 package includes a Krasis-only systemd timer. It starts checking about two minutes after activation and then every 15 minutes, with up to 30 seconds of jitter. It uses a private APT index, the existing signed preview source and a single-package upgrade simulation. The timer leaves Ubuntu's other repositories and daily schedule alone. It skips checks when APT periodic updates or unattended upgrades are explicitly disabled.

The worker predownloads the upgrade without stopping the app. Only the active seat's user can signal readiness over the local socket. The packaged agent waits for one minute of GNOME idle, no active pairing or file maintenance conflict, and, when connected, fresh authenticated peer readiness and a free input lease. The worker rechecks the package plan and waits for a fresh signal before installing from cache. It never accepts package names, paths or commands from a user process. A busy session or an unavailable agent defers this path to the next check. The normal OS updater remains independent.

Install the first timer-equipped package through the existing update path. To stop future accelerated checks, run `sudo systemctl disable --now krasis-update.timer` and let any current package transaction finish. Use `sudo systemctl enable --now krasis-update.timer` to restore them. Inspect `journalctl -u krasis-update.service` for APT errors.

After package installation, the new workspace replaces the old one. An automatic replacement uses the same two-device idle check as Windows when the link is connected. An explicit update request can still ask to pause the input session without waiting for idle evidence. If the old agent is still recovering held input, the updater waits for the relevant session and recovery processes to retire. The workspace resumes the saved connection when the new UI and agent builds match. It honors explicit disconnection and preserves trust data. Approve a Wayland prompt if the desktop requests it.

Windows peers use their own update feed. Do not ask an Ubuntu receiver to enable Windows peer updates. Windows can offer **Disconnect briefly and update now** when a signed bundle is ready. Both devices need an idle-aware agent before automatic pause is available. Use the existing update flow once to get older builds onto the first idle-aware version. Neither automatic nor explicit replacement bypasses desktop permission prompts.


## Reconnection ownership

Windows application replacement and Ubuntu package installation keep their own installers and agent-version checks. On Windows, a pinned update continuation takes precedence over sign-in and scheduled recovery. On Ubuntu, package resume and manual connection commands are serialized by the workspace. A missing reply is observed without automatically replaying the command. These checks use the existing saved fingerprint and manual disconnect state without changing the file format. A still-connecting agent owns its retry loop.

The extended authenticated workspace status (`/v1/status?workspaceInput=2`) projects advertised capabilities and short-lived observations separately. Standard CLI status and `workspaceInput=1` keep their existing response shape. If the peer sends no usable metadata, the UI uses its existing update-channel checks.

## Desktop permission after restart

Since g595, the connection panel separates an update waiting for a safe pause, installation or restart, verification of the replacement agent, and reconnection to the saved device. A staged Windows release and a new Ubuntu executable detected on disk are not reported as running. After the handoff, the workspace checks the local agent protocol, generation and exact build. It confirms reconnection only from a fresh, complete connection and trust read from that same agent instance, matching the saved paired identity. An unreadable settings result, missing runtime proof, approval delay, or unknown connection result is not reported as success.

This is a process-local result, not update history, and completion is shown briefly. An explicit connection action supersedes an unfinished observation. Read-only progress cannot create a new connection attempt or reopen a system permission prompt. Older agents and clients do not need any protocol, pairing data, or settings migration.

A verified update completing does not establish that input sharing has resumed. If Ubuntu asks for input permission, approve it in the system dialog on Ubuntu. A permission timeout leaves the pairing saved and does not keep opening the system dialog. Use **Request permission again** on Ubuntu when ready.

An authenticated approval timeout on the saved peer is shown even if the local agent is still reconnecting. An active local approval prompt takes precedence. Neither outcome sends another reconnect request.

## Update reporting and preview publication (g623)

Starting with g654, both computers display the Ubuntu automatic channel version from the index selected by `/usr/lib/krasis/update.conf`. This is the last version observed by the Krasis APT timer. If the index is missing or unreadable, the version is unknown. Opening the overview does not refresh the network index. Manual PackageKit checks use the system index separately.

The desktop samples its launch record on Windows or the installed dpkg version and local preview index on Ubuntu. Disk checks run asynchronously on phase changes and at most once per minute during steady state. A failed PackageKit install reply triggers one bounded check of the exact installed package version, including its Debian revision. The running executable replacement check still applies.

For each preview channel, verify the immutable artifact before replacing metadata. Run scripts/publish-channel.sh only from the prepared staging directory through the respective publisher. It saves existing metadata, checks the previous Windows feed against the verified input, publishes the entry point last and downloads each asset for byte comparison. On ordinary failure it attempts to restore and verify touched assets. Run sh scripts/test-publish-channel.sh for offline fault injection.

GitHub asset replacement is not atomic. A hard runner stop, lost write access or network outage can interrupt rollback. If restoration is unconfirmed, stop publication, recover the previous signed metadata from the backup while the runner is available, verify the remote assets against it and recheck the signed channel before retrying. Windows and Ubuntu are independent publications.


## Unified preview release

Set AgentGeneration, commit English notes under `docs/releases/wifi-gN.md` and push main. From any authorized machine run `gh workflow run wifi-preview.yml -R 0disoft/krasis --ref main -f generation=N`, replacing N with the number. A fresh runner builds both packages. Publication requires successful Windows and Linux push CI for that exact main commit. Verify the tag and download checksums, the signed Windows feed and the APT candidate before announcing success.

The main-only wifi-preview environment owns KRASIS_RELEASE_PRIVATE_KEY, KRASIS_RELEASE_PUBLIC_KEY and KRASIS_APT_PRIVATE_KEY_B64 (base64-encoded binary GPG export). KRASIS_PREVIEW_BUILD_PUBLIC_KEY is a repository variable matching the environment public key. Build jobs receive only that public value. Keep offline backups. If a secret leaks, stop publication, revoke access and plan a trusted client key transition before resuming.

On APT failure the workflow attempts to restore the Windows manifest after the APT publisher rolls back its own changes. Retry failed jobs to reuse the same immutable packages. Never move a published tag or overwrite a package. For interrupted publication inspect the previous-metadata artifact (14 days), verify signatures and confirm no newer channel exists before restoring affected assets with the entry point last. A restored channel cannot undo an installed update. Ship a higher generation for client corrections.

## 2.x 미리보기 배포 전 확인

설치판 버전과 입력 규격 번호는 서로 독립적이다. `scripts/preview-base.sh`,
PackageKit 후보 판정과 Ubuntu 자동 설치기는 기존 버전 외에 2.0.0부터
2.9.0까지 패치 번호가 0인 버전만 추가로 허용한다. 2.x도 g678보다 높은
배포 세대가 필요하다. 버전이 바뀌면 기존 설치 세대보다 커야 한다.
Windows 피드는 배포 세대와 서명된 번들을 사용한다.

먼저 이 판정 코드가 포함된 중간판을 두 운영체제에서 설치하고 다음 세대의
후보를 인식하는지 확인한다. 중간판 설치를 건너뛴 Ubuntu 기기는 구형 설치기가
2.x 후보를 거부할 수 있으므로 공식 패키지로 수동 설치한다. 원래 배포 세대로
되돌리지 않는다. 복구판도 더 높은 세대로 발행한다. TEST 입력 실험을
통과해도 중간판의 실제 설치와 복구를 확인하기 전까지 자동 배포를 보류한다.

## 일반판 0.10.0 전환

버전 정책은 `scripts/preview-versions.json`에서 관리한다. 변경 후
`python3 scripts/generate-preview-versions.py`로 빌드·PackageKit·APT 판정을 동기화하고
`python3 scripts/generate-preview-versions.py --check`와
`python3 -B scripts/test-ubuntu-update.py`, `go test ./internal/workspacehost`로 검사한다.
공통 버전 사례는 `scripts/preview-cases.json`에 둔다.

먼저 0.9.4 g679 중간판을 두 채널에 배포하고 기존 설치판이 새 판정을 갖췄는지 확인한다.
그 뒤 0.10.0 g680 이상을 발행한다. 두 세대를 한꺼번에 최신으로 교체하면
중간판을 건너뛴 Ubuntu 자동 설치기가 새 후보를 거부한다. 그 경우 공식 릴리스의
서명 검증된 패키지를 수동 설치한다. 최초 0.10.0 배포 전 두 채널의 실제 세대와
APT 버전 순서를 다시 확인한다. 이미 설치된 판의 복구는 버전 역행 없이 더 높은
세대의 수정판으로 진행한다. 0.10.0부터 0.16.0까지 패치 0만 추가로 허용한다.

### 일반판 0.16.0 확인

g678에서 g686으로 자동 설치하려면 먼저 0.9.4 g679가 필요하다.
[격리 설치 검수](../validation/minor-016.md)에서 g679는 0.16.0 g686 후보를
인식했다. 중간판 뒤에 g680부터 g685까지를 각각 설치할 필요는 없다.
관리 앱·실행 에이전트·설치 버전은 각 PC의 채널 후보와 비교한다. 한쪽의
후보가 없거나 연결 상대를 확인할 수 없으면 양쪽 완료를 표시하지 않는다.
다른 PC로 전환해도 완료한 업데이트의 로컬 이력은 유지된다.
