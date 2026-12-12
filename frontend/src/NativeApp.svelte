<script>
  import { onMount, tick } from 'svelte';
  import { inputMaintenanceNotice, inputSetupNotice } from './input-maintenance-notice.js';
  import UpdateSettings from './UpdateSettings.svelte';
  import AppSettings from './AppSettings.svelte';
  import { appReleaseNotice, emptyAppSettings } from './app-settings-bridge.js';
  import DeviceFiles from './DeviceFiles.svelte';
  import DeviceDirectory from './DeviceDirectory.svelte';
  import { workspaceInputDefault, workspaceModes, workspaceTargets } from './workspace-profiles.js';
  import GroupedPeerOptions from './GroupedPeerOptions.svelte';
  import ClipboardShelf from './ClipboardShelf.svelte';
  import KeyboardPanel from './KeyboardPanel.svelte';
  import PeerAppButton from './PeerAppButton.svelte';
  import { createAppOpenBridge } from './app-open-bridge.js';
  import { createUIReplacementBridge, emptyUIReplacement } from './ui-replacement-bridge.js';
  import { createUpdateSettingsBridge } from './update-settings-bridge.js';
  import Icon from './Icon.svelte';
  import WindowTitlebar from './WindowTitlebar.svelte';
  import monitor from './assets/monitor.png';
  import { createBridge } from './bridge.js';
  import { workspaceUpdateNotice, workspaceUpdatePhase } from './update-progress.js';
  import { createClipboardBridge, clipboardAccessNeedsApproval, clipboardTransferLabelKey } from './clipboard-bridge.js';
  import { createPairingBridge } from './pairing-bridge.js';
  import { createLayoutBridge } from './layout-bridge.js';
  import EdgeOverlap from './EdgeOverlap.svelte';
  import { overlapNotice, oppositeEdge, validOverlap } from './edge-overlap.js';
  import { createLayoutController, hasSavedLayout } from './layout-controller.js';
  import { createDiagnosticsBridge } from './diagnostics-bridge.js';
  import { resolveLocale } from './i18n.js';
  import { nativeText } from './native-i18n.js';
  import { createOperationGate } from './operation-gate.js';
  import { createPairingController } from './pairing-controller.js';
  import { createWorkspacePoll, pollStatus, workspacePeerSelection } from './workspace-poll.js';
  import { inputSwitchInProgress, inputSwitchNotice, readInputSwitchStatus } from './input-switch-status.js';
  import { createTrayLocaleSync } from './tray-locale.js';
  import { workspaceConnectionBadge, workspaceConnectionNotice, workspaceInputDisplay, workspacePlacementNotice } from './workspace-input.js';
  const linux = import.meta.env.VITE_KRASIS_PLATFORM === 'linux';
  let saved;
  try { saved = localStorage.getItem('krasis.workspace.locale'); } catch {}
  let locale = $state(resolveLocale(saved, navigator.languages));
  let syncTrayLocale = $state.raw();
  let trayLocaleFailed = $state(false);
  let snapshot = $state({state:'UNKNOWN', peerAlias:'', peers:[], code:'preparing', inputSetup:'UNKNOWN'});
  let selected = $state('');
  let busy = $state(false);
  let linuxRecovering = $state(false);
  let linuxRecoveryError = $state('');
  let windowRuntime = $state.raw();
  let windowVersion = $state('');
  let windowMaximised = $state(false);
  let windowFocused = $state(true);
  let windowBusy = false;
  let windowStateEpoch = 0;
  let windowEvents = [];
  let inputBusy = $state(false);
  let error = $state('');
  let bridge = $state.raw();
  let clipboardBridge;
  let pairingController;
  let layoutBridge;
  let layoutController;
  let diagnosticsBridge = $state.raw();
  let diagnostics = $state({code:'unavailable',saved:false,received:false,transfer:'UNKNOWN'});
  let diagBusy = $state(false);
  let diagAction = $state(false);
  let diagNotice = $state('');
  let diagFolderFailed = $state(false);
  let diagnosticsDlg;
  let updateSettingsBridge = $state.raw();
  let appOpenBridge = $state.raw();
  let updatesDlg;
  let settingsDlg;
  let deviceDirectoryDlg;
  let deviceDirectoryOpen = $state(false);
  let switchingInput = $state('');
  let requestReleasing = $state(false);
  let switchRequestEpoch = 0;
  let readSwitchProgress;
  async function refreshSwitchRequest() {
    if (!switchingInput || !readSwitchProgress || disposed) return;
    const epoch = switchRequestEpoch;
    const progress = readInputSwitchStatus(await readSwitchProgress());
    if (!disposed && epoch === switchRequestEpoch && progress?.target === switchingInput && progress.phase === 'RELEASING') {
      requestReleasing = true;
    }
  }
  let directorySwitchNotice = $state('');
  let deviceGroups = $state.raw({});
  let deviceGroupsUnavailable = $state(false);
  let deviceGroupsLoading = $state(true);
  let deviceGroupsBridge = $state.raw();
  let previewBridge = $state.raw();
  let profiles = $state.raw();
  let profileBusy = $state(false);
  let profileStatus = $state('');
  let profileBridge;
  let pendingInputDefault = false;
  const profileNameKey = $derived(workspaceModes.find(([mode]) => mode === profiles?.active && mode !== 'ALL')?.[1]);
  const profileFilePeer = $derived(workspaceTargets(profiles)?.filePeer ?? '');

  function applyProfileInput(value) {
    if (!pendingInputDefault || busy || inputBusy || switchBusy || pairing.job) return;
    const preferred = workspaceInputDefault(value, profiles);
    if (preferred === undefined) return;
    if (preferred) selected = preferred;
    pendingInputDefault = false;
  }

  async function changeProfile(action, mode, inputPeer, filePeer) {
    if (disposed || profileBusy) return;
    profileBusy = true;
    profileStatus = '';
    try {
      const result = await profileBridge[action](mode, inputPeer, filePeer);
      if (disposed) return;
      if (result?.code === 'ok') {
        const changed = result.profiles.active !== profiles?.active ||
          workspaceTargets(result.profiles)?.inputPeer !== workspaceTargets(profiles)?.inputPeer;
        profiles = result.profiles;
        if (changed) {
          pendingInputDefault = true;
          applyProfileInput(snapshot);
        }
        if (action === 'targets') profileStatus = 'saved';
      } else {
        profileStatus = result?.code === 'stale_peer' ? 'stale_peer' : 'unavailable';
      }
    } catch {
      if (!disposed) profileStatus = 'unavailable';
    } finally {
      if (!disposed) profileBusy = false;
    }
  }
  async function loadDeviceGroups() {
    try {
      const result = await deviceGroupsBridge.list();
      if (!disposed && result?.code === 'ok') {
        deviceGroups = result.groups ?? {};
        deviceGroupsUnavailable = false;
      } else if (!disposed) deviceGroupsUnavailable = true;
    } catch {
      if (!disposed) deviceGroupsUnavailable = true;
    } finally {
      if (!disposed) deviceGroupsLoading = false;
    }
  }
  async function saveDeviceGroup(peer, group) {
    try {
      const result = await deviceGroupsBridge.save(peer, group);
      if (!disposed && result?.code === 'ok') deviceGroups = result.groups ?? {};
      return ['ok', 'invalid', 'stale_peer'].includes(result?.code) ? result.code : 'unavailable';
    } catch {
      return 'unavailable';
    }
  }
  async function openDeviceDirectory() {
    if (!deviceGroupsBridge || !deviceDirectoryDlg || deviceDirectoryDlg.open) return;
    openDialog(deviceDirectoryDlg);
    deviceDirectoryOpen = true;
    directorySwitchNotice = '';
    await tick();
    if (deviceDirectoryDlg.open) focusFirstControl(deviceDirectoryDlg);
  }
  async function switchInput(peer) {
    if (disposed || !canSwitchInput) return;
    directorySwitchNotice = '';
    switchingInput = peer.fingerprint;
    requestReleasing = false;
    ++switchRequestEpoch;
    const value = await workspaceOperation(async () => {
      if (disposed) return;
      try {
        const result = await bridge.switchInput(peer);
        if (!disposed && result.code !== 'unavailable') applyWorkspaceSnapshot(result, 'switch');
        return result.code;
      } catch {
        return 'outcome_unknown';
      }
    });
    if (disposed) return;
    switchingInput = '';
    ++switchRequestEpoch;
    if (value === 'ok') deviceDirectoryDlg?.close();
    else directorySwitchNotice = value ?? 'busy';
  }
  let deviceFilesDlg;
  let deviceFilesOpen = $state(false);
  let fileBridge = $state.raw();
  let fileStatusUnavailable = $state(false);
  let fileResult = $state({ code:'', transfers:{} });
  let fileBusy = $state('');
  let fileEpoch = 0;
  let filePollAt = 0;
  let fileReading = false;
  const waitingBatch = $derived(fileResult.transfers?.batch?.state === 'WAITING' && snapshot.peers.some(peer => peer.fingerprint === fileResult.transfers.batch.peer));
  const incomingFileCount = $derived((fileResult.transfers?.incoming ?? []).filter(job =>
    job.state === 'WAITING' && snapshot.peers.some(peer => peer.fingerprint === job.peer)).length + Number(waitingBatch));
  async function pollDeviceFiles(force = false) {
    if (disposed || !fileBridge || fileBusy || fileReading || (!deviceFilesOpen && !snapshot.peers.length)) return;
    const now = performance.now();
    if (!force && now < filePollAt) return;
    filePollAt = now + (deviceFilesOpen ? 1400 : 4000);
    fileReading = true;
    const epoch = fileEpoch;
    const withHistory = deviceFilesOpen;
    try {
      const result = await fileBridge.status(withHistory);
      if (disposed || fileBusy || epoch !== fileEpoch) return;
      fileStatusUnavailable = result?.code !== 'ok';
      if (!fileStatusUnavailable) {
        const transfers = result.transfers ?? {};
        fileResult = { code: fileResult.code, transfers: withHistory ? transfers : {
          ...transfers, history: fileResult.transfers?.history, historyUnavailable: fileResult.transfers?.historyUnavailable,
        } };
      }
    } catch {
      if (!disposed && !fileBusy && epoch === fileEpoch) fileStatusUnavailable = true;
    } finally {
      fileReading = false;
    }
  }
  async function runDeviceFile(action, peer, id) {
    if (!fileBridge || fileBusy || disposed) return;
    fileBusy = action;
    ++fileEpoch;
    try {
      const result = await fileBridge[action](peer, id);
      if (disposed) return;
      fileResult = { code: result?.code ?? 'unavailable', transfers: result?.transfers ? {
        ...result.transfers, queue: result.transfers.queue ?? fileResult.transfers?.queue,
        history: fileResult.transfers?.history, historyUnavailable: fileResult.transfers?.historyUnavailable,
      } : fileResult.transfers };
    } catch {
      if (!disposed) fileResult = { code:'unavailable', transfers:fileResult.transfers };
    } finally {
      if (!disposed) {
        fileBusy = '';
        void pollDeviceFiles(true);
      }
    }
  }
  async function pickDeviceBatchFolder(peer, id) {
    if (disposed || !fileBridge || fileBusy) return {code:'busy'};
    fileBusy = 'batchFolder';
    ++fileEpoch;
    try {
      return await fileBridge.batchFolder(peer, id);
    } catch {
      return {code:'unavailable'};
    } finally {
      if (!disposed) {
        fileBusy = '';
        void pollDeviceFiles(true);
      }
    }
  }
  async function openDeviceFiles() {
    if (!fileBridge || !deviceFilesDlg || deviceFilesDlg.open) return;
    openDialog(deviceFilesDlg);
    deviceFilesOpen = true;
    filePollAt = 0;
    void pollDeviceFiles(true);
    await tick();
    if (deviceFilesDlg.open) focusFirstControl(deviceFilesDlg);
  }
  let shelfDlg;
  let shelfBridge = $state.raw();
  let shelfOpen = $state(false);
  async function openShelf() {
    if (!shelfBridge || !shelfDlg) return;
    if (!shelfDlg.open) {
      openDialog(shelfDlg);
      shelfOpen = true;
      await tick();
    }
    if (shelfDlg.open) shelfDlg.querySelector('[data-shelf-search]')?.focus();
  }
  let settingsOpen = $state(false);
  let inboundControl;
  let inboundBusy = $state(false);
  let inboundFailed = $state(false);
  async function setInboundControl(allow) {
    const peer = selectedPeer;
    if (!inboundControl || inboundBusy || busy || snapshot.state !== 'LOCAL' || !peer) return;
    inboundBusy = true;
    inboundFailed = false;
    try {
      if (await inboundControl(peer.fingerprint, allow) !== true) inboundFailed = true;
      await run('refresh');
    } catch { if (!disposed) inboundFailed = true; }
    finally { if (!disposed) inboundBusy = false; }
  }
  let appSettingsCode = $state('checking');
  let releaseState = $state('IDLE');
  let releasePreferences = $state(emptyAppSettings());
  let readyReleaseGeneration = $state(0);
  let uiReplacementBridge;
  let uiReplacement = $state(emptyUIReplacement());
  let uiReplacementBusy = $state(false);
  let uiReplacementEpoch = 0;
  async function pollUIReplacement() {
    if (!uiReplacementBridge || disposed || uiReplacementBusy) return;
    const epoch = uiReplacementEpoch;
    const next = await uiReplacementBridge.status();
    if (!disposed && epoch === uiReplacementEpoch) uiReplacement = next;
  }
  async function retryUIReplacement() {
    if (!uiReplacementBridge || disposed || uiReplacementBusy || !uiReplacement.canRetry) return;
    uiReplacementBusy = true;
    ++uiReplacementEpoch;
    try {
      const next = await uiReplacementBridge.retry();
      if (!disposed) uiReplacement = next;
    } finally { if (!disposed) uiReplacementBusy = false; }
  }
  let updatesOpen = $state(false);
  let opener = null;
  function focusFirstControl(dlg) {
    const controls = dlg?.querySelectorAll('select:not([disabled]), input:not([disabled]), summary, button:not([disabled]):not([data-window-control])') ?? [];
    [...controls].find(control => control.getClientRects().length > 0)?.focus();
  }
  function openDialog(dlg) { if (!dlg || dlg.open) return; opener = document.activeElement; dlg.showModal(); if (dlg === settingsDlg) settingsOpen = true; focusFirstControl(dlg); }
  function restoreDialogFocus() { if (opener && opener.focus) opener.focus(); opener = null; }
  async function openUpdates() { if (!updatesDlg || updatesDlg.open) return; opener = document.activeElement; updatesOpen = true; await tick(); if (updatesDlg.open) { focusFirstControl(updatesDlg); return; } updatesDlg.showModal(); await tick(); focusFirstControl(updatesDlg); }
  let clipboard = $state({peer:'',code:'unavailable'});
  let pairing = $state({schema:'krasis.pairing/v1',code:'ok',pin:'',job:'',alias:'',candidates:[]});
  let layout = $state({edge:'RIGHT',rearm:32,code:'unavailable'});
  let layoutPeer = $state('');
  let candidate = $state('');
  let pinInput = $state('');
  let clipBusy = $state(false);
  let pairBusy = $state(false);
  let pairNotice = $state('');
  let clipNotice = $state('');
  let clipError = $state.raw();
  let consent;
  let pairingDlg;
  let consentPeer = '';
  let disposed = false;
  const workspacePoll = createWorkspacePoll({
    read: () => bridge.refresh(),
    ready: () => !!bridge && !busy && !disposed,
    apply: value => applyWorkspaceSnapshot(value),
    failed: workspaceUnavailable,
  });
  const workspaceOperation = createOperationGate(value => {
    if (!disposed) {
      if (value) workspacePoll.invalidate();
      busy = value;
    }
  });
  const clipboardOperation = createOperationGate(value => { if (!disposed) clipBusy = value; });
  const pairingOperation = createOperationGate(value => { if (!disposed) pairBusy = value; });
  const diagnosticsOperation = createOperationGate(value => { if (!disposed) diagBusy = value; });
  const t = key => nativeText(locale, key);
  async function refreshWindowState() {
    if (!windowRuntime || disposed) return;
    const epoch = ++windowStateEpoch;
    try {
      const [maximised, focused] = await Promise.all([windowRuntime.IsMaximised(), windowRuntime.IsFocused()]);
      if (!disposed && epoch === windowStateEpoch) { windowMaximised = maximised === true; windowFocused = focused === true; }
    } catch { /* Window state is optional; never refresh or restart the renderer. */ }
  }
  async function windowAction(action) {
    if (!windowRuntime || windowBusy || disposed) return;
    const method = {minimise:'Minimise',maximise:'ToggleMaximise',close:'Close'}[action];
    if (!method) return;
    windowBusy = true;
    try { await windowRuntime[method](); await refreshWindowState(); }
    catch { if (!disposed) error = 'window_control_failed'; }
    finally { windowBusy = false; }
  }
  const maintenanceNotice = $derived(inputMaintenanceNotice(snapshot, locale));
  const setupNotice = $derived(inputSetupNotice(snapshot, inputBusy));
  const selectedPeer = $derived(snapshot.peers.find(p => p.fingerprint === selected));
  const clipboardKnown = $derived(clipboard.code === 'ok');
  const clipboardEnabled = $derived(clipboardKnown && !!clipboard.peer);
  const clipboardAlias = $derived(snapshot.peers.find(p => p.fingerprint === clipboard.peer)?.alias ?? '');
  const canRetryClipboard = $derived(linux && clipboardEnabled && clipboardAccessNeedsApproval(clipboard.access));
  const clipboardTransfer = $derived(clipboardEnabled &&
    !(clipboard.transfer?.state === 'APPLIED' && clipboard.access && clipboard.access !== 'READY') ? clipboard.transfer : null);
	const clipboardTransferLabel = $derived(clipboardTransfer ? t(clipboardTransferLabelKey(clipboardTransfer)) : '');
  const canDisconnect = $derived(['CONNECTING','CONNECTED','RECONNECTING'].includes(snapshot.state));
  const shownEdge = $derived(layoutPeer && layoutPeer === selected ? layout.edge : null);
  const verticalPlacement = $derived(shownEdge === 'TOP' || shownEdge === 'BOTTOM');
  const peerFirst = $derived(shownEdge === 'LEFT' || shownEdge === 'TOP');
  const firstPosition = $derived(verticalPlacement ? 'above' : 'left');
  const secondPosition = $derived(verticalPlacement ? 'below' : 'right');
  const inputDisplay = $derived(workspaceInputDisplay(snapshot, selectedPeer, shownEdge));
  const switchBusy = $derived(inputSwitchInProgress(snapshot.inputSwitch));
  const switchNotice = $derived(inputSwitchNotice(snapshot.inputSwitch));
  const switchTarget = $derived(snapshot.peers.find(p => p.fingerprint === snapshot.inputSwitch?.target)?.alias);
  const canRetryPermission = $derived(linux && snapshot.inputPermissionExpired && !!selectedPeer && selectedPeer.alias === snapshot.peerAlias);
  const progressNotice = $derived(workspaceConnectionNotice(snapshot, inputDisplay, canRetryPermission, !!selectedPeer));
  const updatePhase = $derived(workspaceUpdatePhase(snapshot));
  const updateNotice = $derived(workspaceUpdateNotice(snapshot));
  const localizedUpdateNotice = $derived(updateNotice ? t(updateNotice).replace('{device}', () => inputDisplay.platform || peerName) : '');
  const connectionBadge = $derived(workspaceConnectionBadge(snapshot, inputDisplay, canRetryPermission));
  const savedOverlap = $derived(shownEdge && validOverlap(layout.overlap) ? layout.overlap : null);
  const placementNotice = $derived(overlapNotice(shownEdge, savedOverlap, selectedPeer) || workspacePlacementNotice(shownEdge, selectedPeer));
  const connectionNotice = $derived(snapshot.state !== 'CONNECTED' && placementNotice &&
    (!progressNotice || progressNotice === 'workspace_peer_waiting') ? placementNotice : progressNotice);
  const localPlatform = linux ? 'Ubuntu' : 'Windows';
  const peerName = $derived(snapshot.peerAlias || selectedPeer?.alias || '—');
  const indicatorIcons = { both: 'arrows-horizontal', left: 'arrow-left', right: 'arrow-right', waiting: 'wait' };
  const canPlace = $derived(snapshot.state === 'LOCAL' && hasSavedLayout(layout, layoutPeer, selectedPeer?.fingerprint) && !pairing.job && !busy && !switchBusy);
  const canSwitchInput = $derived(!!bridge && !busy && !switchBusy && !inputBusy && !pairBusy && !pairing.job &&
    ['LOCAL', 'CONNECTING', 'CONNECTED', 'RECONNECTING'].includes(snapshot.state) &&
    !['INSTALLING', 'RESTARTING'].includes(updatePhase));
  const activeDirectoryPeer = $derived(snapshot.state !== 'LOCAL' ? snapshot.peerAlias : '');
  const canPair = $derived(snapshot.state === 'LOCAL' && !switchBusy && !pairing.job && !busy && !pairBusy);
  async function runDiagnostics(action, background = false) {
    if (!diagnosticsBridge || diagBusy || disposed) return;
    await diagnosticsOperation(async () => {
      if (disposed) return;
      diagAction = action !== 'status';
      try {
        const value = await (action === 'status' ? diagnosticsBridge.status() :
          action === 'open' ? diagnosticsBridge.open() : diagnosticsBridge.collect());
        if (disposed) return;
        diagnostics = value;
        if (action === 'open') diagFolderFailed = value.code !== 'ok';
        else if (action === 'collect' || action === 'status' && value.collection) {
          diagNotice = 'diag_' + value.code;
          if (action === 'collect') diagFolderFailed = false;
        }
      } finally { if (!disposed) diagAction = false; }
    }, background);
  }
  async function setClipboard(peer,enable) {
    if (!clipboardBridge || clipBusy || disposed) return;
    await clipboardOperation(async () => {
      if (disposed) return;
      const value=await clipboardBridge.set(peer,enable);
      if(!disposed) {clipboard=value;clipNotice=value.code==='ok'?'':value.code==='rejected'?'clipboard_rejected':value.code; if(clipNotice) { await tick(); clipError?.focus(); }}
    });
  }
  async function retryClipboardPermission() {
    if (!clipboardBridge || !canRetryClipboard || clipBusy || disposed) return;
    await clipboardOperation(async () => {
      const value = await clipboardBridge.retry(clipboard.peer);
      if (disposed) return;
      if (value.code === 'ok') {
        clipboard = value;
        clipNotice = '';
      } else {
        clipNotice = 'clipboard_retry_failed';
        await tick();
        clipError?.focus();
      }
    });
  }
  function toggleClipboard() {
    if (!clipboardKnown) return;
    if(clipboard.peer) {void setClipboard(clipboard.peer,false);return;}
    if(!selectedPeer)return;
    consentPeer=selectedPeer.fingerprint;
    openDialog(consent);
  }
  async function runPair(action, background = false) {
    if (!pairingController || pairBusy || disposed) return;
    await pairingController.run(action, background);
  }
  async function swap() {
    if (!layoutController || !selectedPeer || !canPlace) return;
    await layoutController.set(selectedPeer.fingerprint, layout.edge === 'LEFT' ? 'RIGHT' : 'LEFT');
  }
  async function setPlacement(edge) {
    if (!layoutController || !selectedPeer || !canPlace || edge === layout.edge) return;
    await layoutController.set(selectedPeer.fingerprint, edge);
  }
  async function setOverlap(value) {
    if (!layoutController || !selectedPeer || !canPlace) return;
    await layoutController.overlap(selectedPeer.fingerprint, value);
  }
  async function setRearm(distance) {
    if (!layoutController || !selectedPeer || !canPlace) return;
    await layoutController.rearm(selectedPeer.fingerprint, distance);
  }
  async function run(action, background = false) {
    if (action === 'refresh' && background) return workspacePoll.refresh();
    if (busy || !bridge || disposed || (action === 'connect' && placementNotice)) return;
    const peer = selectedPeer;
    await workspaceOperation(async () => {
      if (disposed) return;
      const linuxRecovery = linux && action === 'restart';
      if (linuxRecovery) {
        linuxRecovering = true;
        linuxRecoveryError = '';
      }
      try {
        const value = await (action === 'input' ? bridge.inputRefresh() : action === 'connect' ? bridge.connect(peer) : action === 'disconnect' ? bridge.disconnect() : action === 'restart' ? bridge.restart() : action === 'recheck' ? bridge.refreshNow() : bridge.refresh());
        if (disposed) return;
        applyWorkspaceSnapshot(value, action);
      } catch {
        if (!disposed) workspaceUnavailable();
      } finally {
        if (!disposed && linuxRecovery) linuxRecovering = false;
      }
    }, background);
  }
  function workspaceUnavailable() {
    snapshot = {state:'UNKNOWN', peerAlias:'', peers:[], code:'unavailable'};
    error = 'unavailable';
  }
  function applyWorkspaceSnapshot(value, action = 'refresh') {
    // Native lifecycle contention is not a new device observation.
    // Keep the selection and show the refusal without replaying the action.
    if (value.code === 'busy') { error = 'busy'; return; }
    snapshot = value;
    selected = workspacePeerSelection(value, selected);
    applyProfileInput(value);
    if (linux && action === 'restart' && value.code !== 'ok') linuxRecoveryError = value.code;
    else if (value.state !== 'FAULTED' && value.state !== 'UNKNOWN') linuxRecoveryError = '';
    const code = linux && value.code === 'recovery_required' ? 'linux_recovery_required' : value.code;
    error = ['ok', 'desktop_recovery_waiting'].includes(code) || code.startsWith('input_refresh_') ? '' : code;
    if (action === 'input' && (value.code === value.inputRefreshCode || value.code === value.reconnectCode)) error = '';
  }
  async function refreshInput() {
    if (busy || inputBusy || !bridge) return;
    inputBusy = true;
    try { await run('input'); }
    finally { if (!disposed) inputBusy = false; }
  }
  onMount(() => {
    let timer;
    async function poll() {
      if (new URLSearchParams(location.search).get('smoke') === '1') {
        await run('refresh', true);
        const { Call } = await import(/* @vite-ignore */ '/wails/runtime.js');
        await Call.ByName('github.com/0disoft/krasis/internal/workspacehost.WorkspaceSmoke.Report', snapshot.schema ?? '', snapshot.state, snapshot.code);
        return;
      }
      await pollStatus([
        async () => {
          await run('refresh', true);
          if (!disposed && layoutController && selected) await layoutController.status(selected);
        },
        async () => {
          if (clipBusy || disposed || !clipboardBridge) return;
          await clipboardOperation(async () => {
            if (disposed) return;
            const value=await clipboardBridge.status();
            if(!disposed) clipboard=value;
          }, true);
        },
        async () => { if (!pairBusy && !disposed && pairingController) await runPair('status', true); },
        async () => { if (!disposed && !diagBusy && diagnosticsBridge) await runDiagnostics('status', true); },
        async () => { if (!disposed) await pollUIReplacement(); },
        async () => { await pollDeviceFiles(); },
        refreshSwitchRequest,
      ]);
      if (!disposed) timer = setTimeout(poll, 1500);
    }
    void (async () => {
      try {
        const { Call, Window, Events } = await import(/* @vite-ignore */ '/wails/runtime.js');
        if (disposed) return;
        const name = 'github.com/0disoft/krasis/internal/workspacehost.WorkspaceService.';
        if (linux) inboundControl = (fp, allow) => Call.ByName(name + 'SetInboundControl', fp, allow);
        syncTrayLocale = createTrayLocaleSync(value => Call.ByName(name+'SetTrayLocale', value), failed => { if (!disposed) trayLocaleFailed = failed; });
        windowRuntime = Window;
        for (const event of ['common:WindowMaximise','common:WindowUnMaximise','common:WindowFocus','common:WindowLostFocus']) {
          windowEvents.push(Events.On(event, refreshWindowState));
        }
        deviceGroupsBridge = {
          list: () => Call.ByName(name+'DeviceGroups'),
          save: (peer, group) => Call.ByName(name+'SetDeviceGroup', peer, group),
        };
        previewBridge = {
          read: () => Call.ByName(name+'ThreeDeviceLayout'),
          save: (first, second) => Call.ByName(name+'SetThreeDeviceLayout', first, second),
        };
        void loadDeviceGroups();
        profileBridge = {
          list: () => Call.ByName(name+'WorkspaceProfiles'),
          select: mode => Call.ByName(name+'SelectWorkspaceProfile', mode),
          targets: (mode, inputPeer, filePeer) => Call.ByName(name+'SetWorkspaceTargets', mode, inputPeer, filePeer),
        };
        void changeProfile('list');
        fileBridge = {
          status: history => Call.ByName(name + (history ? 'DeviceFilesHistory' : 'DeviceFilesStatus')),
          send: peer => Call.ByName(name+'DeviceFileSend', peer, locale),
          accept: (peer, id) => Call.ByName(name+'DeviceFileAccept', peer, id, locale),
          decline: (peer, id) => Call.ByName(name+'DeviceFileDecline', peer, id),
          batchFolder: (peer, id) => Call.ByName(name+'DeviceFileBatchFolder', peer, id, locale),
          batchAccept: (peer, id) => Call.ByName(name+'DeviceFileBatchAccept', peer, id),
          batchDecline: (peer, id) => Call.ByName(name+'DeviceFileBatchDecline', peer, id),
          cancel: (peer, id) => Call.ByName(name+'DeviceFileCancel', peer, id),
          openFolder: (peer, id) => Call.ByName(name+'DeviceFileOpenFolder', peer, id),
          queuePause: (_peer, id) => Call.ByName(name+'DeviceFileQueuePause', id),
          queueResume: (_peer, id) => Call.ByName(name+'DeviceFileQueueResume', id),
          queueRemove: (_peer, id) => Call.ByName(name+'DeviceFileQueueRemove', id),
        };
        shelfBridge = {
          list: query => Call.ByName(name+'ClipboardShelfList', query),
          save: draft => Call.ByName(name+'ClipboardShelfSave', draft),
          remove: id => Call.ByName(name+'ClipboardShelfDelete', id),
          copy: id => Call.ByName(name+'ClipboardShelfCopy', id),
          setFavorite: (id, favorite) => Call.ByName(name+'ClipboardShelfSetFavorite', id, favorite),
          copyPlain: text => Call.ByName(name+'ClipboardShelfCopyPlainText', text),
        };
        async function openShelfFromTray() {
          try {
            if (await Call.ByName(name+'TakeClipboardShelfRequest') && !disposed) await openShelf();
          } catch { /* A stale renderer may outlive the host. */ }
        }
        windowEvents.push(Events.On('krasis:clipboard-shelf', openShelfFromTray));
        void openShelfFromTray();
        void refreshWindowState();
        void Call.ByName(name+'WindowVersion').then(version => {
          if (!disposed && Number.isSafeInteger(version) && version > 0) windowVersion = 'g'+version;
        }).catch(() => {});
        readSwitchProgress = () => Call.ByName(name+'InputSwitchProgress');
        bridge = createBridge({
          Refresh: () => Call.ByName(name + 'Refresh'),
          RefreshNow: () => Call.ByName(name + 'RefreshNow'),
          Connect: (alias, fingerprint) => Call.ByName(name + 'Connect', alias, fingerprint),
          SwitchInput: (alias, fingerprint) => Call.ByName(name + 'SwitchInput', alias, fingerprint),
          Disconnect: () => Call.ByName(name + 'Disconnect'),
          Restart: () => Call.ByName(name + 'Restart'),
          InputRefresh: () => Call.ByName(name + 'InputRefresh'),
        });
        clipboardBridge=createClipboardBridge({
          ClipboardStatus:()=>Call.ByName(name+'ClipboardStatus'),
          ClipboardSet:(peer,enable)=>Call.ByName(name+'ClipboardSet',peer,enable),
          ClipboardRetryPermission:peer=>Call.ByName(name+'ClipboardRetryPermission',peer),
        });
        const pairingBridge=createPairingBridge({
          PairStatus:()=>Call.ByName(name+'PairStatus'),
          PairInvite:()=>Call.ByName(name+'PairInvite'),
          PairSearch:()=>Call.ByName(name+'PairSearch'),
          PairJoin:(id,pin)=>Call.ByName(name+'PairJoin',id,pin),
          PairCancel:()=>Call.ByName(name+'PairCancel'),
        });
        pairingController=createPairingController(pairingBridge, pairingOperation, {
          active: () => !disposed,
          read: () => ({pairing, notice:pairNotice, candidate, pin:pinInput}),
          apply: value => { pairing=value.pairing; pairNotice=value.notice; candidate=value.candidate; pinInput=value.pin; },
          refresh: () => run('refresh', true),
        });
        layoutBridge=createLayoutBridge({
          LayoutStatus:(fp)=>Call.ByName(name+'LayoutStatus',fp),
          LayoutSet:(fp,edge)=>Call.ByName(name+'LayoutSet',fp,edge),
          LayoutRearm:(fp,distance)=>Call.ByName(name+'LayoutRearm',fp,distance),
          LayoutOverlap:(fp,a,b,c,d)=>Call.ByName(name+'LayoutOverlap',fp,a,b,c,d),
        });
        layoutController=createLayoutController(layoutBridge, workspaceOperation, {
          currentPeer: () => disposed ? '' : selected,
          canChange: () => snapshot.state === 'LOCAL' && hasSavedLayout(layout, layoutPeer, selectedPeer?.fingerprint) && !pairing.job && !inputBusy,
          apply: (value, peer) => { layout = value; layoutPeer = peer; },
        });
        diagnosticsBridge=createDiagnosticsBridge({
          DiagnosticsStatus:()=>Call.ByName(name+'DiagnosticsStatus'),
          DiagnosticsCollect:()=>Call.ByName(name+'DiagnosticsCollect'),
          DiagnosticsExport:peer=>Call.ByName(name+'DiagnosticsExport',peer),
          DiagnosticsOpen:()=>Call.ByName(name+'DiagnosticsOpen'),
        });
        updateSettingsBridge=createUpdateSettingsBridge({
          SendUpdate:peer=>Call.ByName(name+'SendUpdate',peer),
          UpdateTransfer:peer=>Call.ByName(name+'UpdateTransfer',peer),
          UpdateSettings:peer=>Call.ByName(name+'UpdateSettings',peer),
          UpdatePermission:(peer,allow)=>Call.ByName(name+'UpdatePermission',peer,allow),
        });
        appOpenBridge=createAppOpenBridge({PeerAppOpen:(peer,id)=>Call.ByName(name+'PeerAppOpen',peer,id)});
        if (!linux) uiReplacementBridge=createUIReplacementBridge({UIReplacementStatus:()=>Call.ByName(name+'UIReplacementStatus'),RetryUIReplacement:()=>Call.ByName(name+'RetryUIReplacement')});
        await poll();
      } catch { if (!disposed) error = 'unavailable'; }
    })();
    return () => { disposed = true; clearTimeout(timer); windowEvents.forEach(off => off()); };
  });
  $effect(() => {
    document.documentElement.lang = locale;
    try { localStorage.setItem('krasis.workspace.locale', locale); } catch {}
    if (syncTrayLocale) void syncTrayLocale(locale);
  });
</script>

{#snippet deviceScreen(name, isLocal, side, alias)}
  <div class="screen" class:peer={!isLocal} title={alias || undefined}>
    <img class="monitor-art" src={monitor} alt="" />
    {#if savedOverlap}
      {@const range = isLocal ? savedOverlap.local : savedOverlap.remote}
      <div class="monitor-overlap" aria-hidden="true" class:confirmed={snapshot.state === 'CONNECTED'}>
        <span data-edge={isLocal ? shownEdge : oppositeEdge[shownEdge]}
          style:--band-start={range.start + '%'} style:--band-size={(range.end - range.start) + '%'}></span>
      </div>
    {/if}
    <div class="screen-content">
      <strong class="peer-name" dir="auto">{name}</strong>
      <span>{t(isLocal ? 'local' : 'peer')}{#if side} · {t(side)}{/if}</span>
    </div>
  </div>
{/snippet}

<WindowTitlebar {locale} version={windowVersion} maximised={windowMaximised} focused={windowFocused} ready={!!windowRuntime} action={windowAction} />
<main class="workspace">
  <h1 class="sr-only">{t('workspace')}</h1>
  <section class="workspace-toolbar" aria-label={t('devices')}>
    <div class="device-controls">
      <label class="device-select">{t('peer')}<select bind:value={selected} onchange={() => { pendingInputDefault = false; }} disabled={busy || switchBusy || snapshot.state !== 'LOCAL'}><option value="">{t('choose')}</option><GroupedPeerOptions peers={snapshot.peers} groups={deviceGroups} {locale} {t} /></select></label>
{#if !linux}      {#key selectedPeer?.fingerprint}<PeerAppButton bridge={appOpenBridge} peer={selectedPeer} {locale} compact />{/key}{/if}
      {#if snapshot.peers.length}<button class="add-device" aria-haspopup="dialog" onclick={() => openDialog(pairingDlg)}><Icon name="plus" size={18} />{t('addDevice')}</button>{/if}
    </div>
    <div class="connection-controls">
    <span class="connection" class:fault={connectionBadge !== 'CONNECTED'} role="status" aria-atomic="true"><span class="status-dot"></span>{t(connectionBadge)}</span>
    <button class="icon-button" aria-label={t('refresh')} title={t('refresh')} disabled={busy || !bridge} onclick={() => run('recheck')}><Icon name="arrows-clockwise" size={18} /></button>
    {#if snapshot.state === 'LOCAL'}
      <button class="primary" disabled={busy || switchBusy || !selectedPeer || !!pairing.job || !!placementNotice} onclick={() => run('connect')}>{t(canRetryPermission ? 'input_permission_retry' : 'connect')}</button>
    {:else if snapshot.state === 'FAULTED' || snapshot.state === 'UNKNOWN'}
      <button disabled={busy || !bridge} onclick={() => run('restart')}>{t('restart')}</button>
    {:else}
      <button disabled={busy || !canDisconnect} onclick={() => run('disconnect')}>{t(snapshot.state === 'CONNECTING' || snapshot.state === 'RECONNECTING' ? 'cancelConnection' : 'disconnect')}</button>
    {/if}
    </div>
  </section>
    {#if linuxRecovering}
      <p class="placement-hint" role="status">{t('linux_recovering')}</p>
    {:else if linuxRecoveryError || error}
      {#if linux && error.startsWith('linux_recovery_attempt_')}
        <p class="placement-hint" role="status">{t(error)}</p>
      {:else}
        <p class="fault-banner" role="alert">
          {t(linuxRecoveryError || error)}
          {#if error === 'recovery_exhausted'}
            <button onclick={() => openDialog(diagnosticsDlg)}>{t('diag_title')}</button>
          {/if}
        </p>
      {/if}
    {/if}
	{#if snapshot.resumeState === 'FAILED'}<p class="release-notice" role="status">{t('resume_save_failed')}</p>{/if}
    {#if !linux && maintenanceNotice}<p class="release-notice" role="status">{maintenanceNotice}</p>{/if}
  {#if ['PREPARING','PENDING','APPLYING','APPLIED','FAILED'].includes(uiReplacement.state)}
    <p class="release-notice" role="status">{#if !uiReplacement.fresh}{t('ui_replacement_stale')} · {/if}{t('ui_replacement_' + uiReplacement.state)} · g{uiReplacement.generation}
      {#if uiReplacement.canRetry}<button disabled={uiReplacementBusy} onclick={retryUIReplacement}>{t('ui_replacement_retry')}</button>{/if}
    </p>
  {/if}
  {#if !linux && setupNotice.key}
    <p class="fault-banner" role="status">{t(setupNotice.key)} {#if !linux && setupNotice.action}<button disabled={busy || !bridge} onclick={refreshInput}>{t(setupNotice.action)}</button>{/if}</p>
  {/if}
  {#if snapshot.boundaryBlocked}<p class="placement-hint" role="status">{t(`boundary_${snapshot.boundaryBlocked}`)}</p>{/if}
  {#if !['ok','checking'].includes(appSettingsCode)}<p class="fault-banner" role="alert">{t(['startup_failed','start_menu_failed','recovery_failed','save_failed','rollback_failed'].includes(appSettingsCode) ? `settings_${appSettingsCode}` : 'settings_failed')} <button onclick={() => openDialog(settingsDlg)}>{t('settings')}</button></p>{/if}
  {#if releaseState === 'AVAILABLE' ||
    (releaseState === 'READY' && (updatePhase !== 'WAITING_SAFE_APPLY' || releasePreferences.autoUpdate !== true)) ||
    ((!snapshot.updatePhase || readyReleaseGeneration > 0) && ['CHECKING','DOWNLOADING','FAILED','INSTALL_FAILED','CANCELLED'].includes(releaseState))}<p class="release-notice" role="status">{appReleaseNotice(releaseState, releasePreferences, locale, readyReleaseGeneration)}</p>{/if}
  <section class="canvas workspace-canvas" aria-label={t('devices')}>
    {#if connectionNotice}
      <p class="input-permission" class:connection-progress={!inputDisplay.permission && !canRetryPermission} role="status">
        <Icon name="info" size={19} />
        {t(connectionNotice).replace('{device}', () => switchNotice ? switchTarget || t('switch_progress_selected_device') : inputDisplay.platform || peerName)}
      </p>
    {/if}
    {#if snapshot.state === 'LOCAL' && snapshot.peers.length === 0}
      <div class="empty-workspace"><Icon name="laptop" size={40} /><h2>{t('welcome_title')}</h2>
        <ol><li>{t('welcome_network')}</li><li>{t('welcome_pair')}</li><li>{t('welcome_move')}</li></ol>
        <button class="primary" aria-haspopup="dialog" onclick={() => openDialog(pairingDlg)}><Icon name="plus" size={18} />{t('welcome_start')}</button>
      </div>
    {:else}
    <div class="screens" class:vertical={verticalPlacement}>
      {#if peerFirst}
        {@render deviceScreen(inputDisplay.platform || peerName, false, firstPosition, peerName)}
      {:else}
        {@render deviceScreen(localPlatform, true, shownEdge && firstPosition, '')}
      {/if}
      {#if inputDisplay.indicator}
        <div class="input-indicator" class:active={['both', 'left', 'right', 'up', 'down'].includes(inputDisplay.indicator)} role="status">
          {#if inputDisplay.indicator === 'up' || inputDisplay.indicator === 'down' || (verticalPlacement && inputDisplay.indicator === 'both')}
            <span class="vertical-direction" aria-hidden="true">{inputDisplay.indicator === 'up' ? '↑' : inputDisplay.indicator === 'down' ? '↓' : '↕'}</span>
          {:else if indicatorIcons[inputDisplay.indicator]}<Icon name={indicatorIcons[inputDisplay.indicator]} size={27} />{/if}
          <span>{t('input_direction_' + inputDisplay.indicator)}</span>
        </div>
      {/if}
      {#if peerFirst}
        {@render deviceScreen(localPlatform, true, secondPosition, '')}
      {:else}
        {@render deviceScreen(inputDisplay.platform || peerName, false, shownEdge && secondPosition, peerName)}
      {/if}
    </div>
    {/if}
  </section>
  <section class="workspace-actions" aria-label={t('workspace_actions')}>
    <div class="clipboard-control">
      <Icon name="clipboard" size={20} />
      <span class="clipboard-label">{t('clipboard')}</span>
      <button type="button" class="switch" role="switch" aria-checked={clipboardEnabled} aria-label={t('clipboard')} aria-describedby="clipboard-state" disabled={clipBusy || !clipboardKnown || (!clipboardEnabled && !selectedPeer)} onclick={toggleClipboard}><span></span></button>
      <span id="clipboard-state" class="utility-state" aria-live="polite">{t(!clipboardKnown ? 'clipboard_unknown' : clipboardEnabled ? 'clipboard_enabled' : 'clipboard_disabled')}{#if clipboardEnabled && clipboardAlias} · {clipboardAlias}{/if}</span>
    </div>
    <div class="utility-actions">
      <button aria-haspopup="dialog" disabled={!deviceGroupsBridge || deviceGroupsLoading} onclick={openDeviceDirectory}><Icon name="monitor" size={18} />{t('device_directory')}{#if profileNameKey}{' · '}{t(profileNameKey)}{/if}</button>
      <button aria-haspopup="dialog" disabled={!fileBridge} onclick={openDeviceFiles}><Icon name="paper-plane-tilt" size={18} />{t('device_files')}{#if incomingFileCount}<span class="file-request-count">{incomingFileCount}</span>{/if}</button>
      <button aria-haspopup="dialog" disabled={!shelfBridge} onclick={openShelf}><Icon name="file-text" size={18} />{t('shelf_title')}</button>
      <button aria-haspopup="dialog" onclick={openUpdates}><Icon name="arrows-clockwise" size={18} />{t('update')}</button>
      <button aria-haspopup="dialog" onclick={() => openDialog(diagnosticsDlg)}><Icon name="info" size={18} />{t('diag_title')}</button>
      <button aria-haspopup="dialog" onclick={() => openDialog(settingsDlg)}><Icon name="gear-six" size={18} />{t('settings')}</button>
    </div>
  </section>
  {#if clipboardEnabled}
    <div class="clipboard-access" aria-label={t('clipboard_access_label')} role="group">
      <div role="status">
        <span>{t('clipboard_access_local')} · {t('clipboard_access_' + (clipboard.access ?? 'UNKNOWN'))}</span>
        <span>{t('clipboard_access_peer')} · {t('clipboard_access_' + (clipboard.peerAccess ?? 'UNKNOWN'))}</span>
        {#if clipboardAccessNeedsApproval(clipboard.peerAccess)}<p>{t('clipboard_retry_on_peer')}</p>{/if}
      </div>
      {#if canRetryClipboard}
        <button type="button" disabled={clipBusy} onclick={retryClipboardPermission}>{t('clipboard_retry_permission')}</button>
      {/if}
    </div>
  {/if}
  {#if clipboardTransfer && (clipboardTransfer.format!=='files' || ['PREPARING','QUEUED','SENDING','RECEIVING','READY','FAILED'].includes(clipboardTransfer.state))}
    <p class="transfer-notice" role="status"><strong>{t('clipboard_transfer_label')}</strong> · {clipboardTransferLabel}{#if ['SENDING', 'RECEIVING'].includes(clipboardTransfer.state) && clipboardTransfer.total > 0} · {Math.floor(clipboardTransfer.bytes * 100 / clipboardTransfer.total)}%{/if}</p>
  {/if}
  {#if clipNotice}<p class="transfer-notice" role="alert" tabindex="-1" bind:this={clipError}>{t(clipNotice)}</p>{/if}
  {#if selectedPeer && layoutPeer === selected && layout.code !== 'ok' && layout.code !== 'unconfigured'}
    <p role="status">{t(layout.code)}</p>
  {/if}
</main>
<dialog class="workspace-settings" bind:this={settingsDlg} aria-labelledby="workspace-settings-title" onclose={() => { settingsOpen = false; restoreDialogFocus(); }}>
  <WindowTitlebar {locale} version={windowVersion} maximised={windowMaximised} focused={windowFocused} ready={!!windowRuntime} action={windowAction} />
  <div class="dlg-head settings-heading"><h2 id="workspace-settings-title">{t('settings')}</h2><span>Krasis {windowVersion}</span></div>
  <div class="dlg-body settings-body">
    <section class="settings-section">
      <h3>{t('placement_settings')}</h3>
      <div class="placement-settings">
        {#if layout.verticalAvailable}
          <label class="rearm-field">{t('placementReady')}
            <select disabled={!canPlace} value={shownEdge ?? ''} onchange={e => setPlacement(e.currentTarget.value)}>
              <option value="" disabled>—</option><option value="LEFT">{t('left')}</option><option value="RIGHT">{t('right')}</option>
              <option value="TOP">{t('above')}</option><option value="BOTTOM">{t('below')}</option>
            </select>
          </label>
        {:else}
          <button disabled={!canPlace} onclick={swap}><Icon name="arrows-left-right" size={18} />{t('swap')}</button>
        {/if}
        <label class="rearm-field">{t('rearm')}<select disabled={!canPlace} value={layoutPeer === selected ? layout.rearm ?? '' : ''} onchange={e => setRearm(Number(e.currentTarget.value))}><option value="" disabled>—</option>{#each [32,64,128] as value}<option {value}>{value}px</option>{/each}</select></label>
      </div>
      {#if layoutPeer === selected && shownEdge && (layout.overlapAvailable || savedOverlap)}
        {#key selected + ':' + shownEdge + ':' + JSON.stringify(savedOverlap)}
          <EdgeOverlap edge={shownEdge} peer={snapshot.code === 'ok' ? selectedPeer : undefined} saved={savedOverlap} disabled={!canPlace}
            available={layout.overlapAvailable === true} {t} save={setOverlap} setEdge={setPlacement} />
        {/key}
        {#if layout.code === 'overlap_unavailable' || layout.code === 'rejected' || layout.code === 'unavailable'}
          <p role="status">{t('overlap_save_failed')}</p>
        {/if}
      {/if}
      {#if placementNotice}<p role="status">{t(placementNotice)}</p>{/if}
      {#if snapshot.state !== 'LOCAL'}<p>{t('placementLocked')}</p>
      {:else if selectedPeer && layoutPeer === selected && layout.code === 'unconfigured'}<p>{t('unconfigured')}</p>{/if}
    </section>
{#if !linux}    <section class="settings-section"><KeyboardPanel peer={selected} {locale} active={settingsOpen} /></section>{/if}
{#if !linux}    <section class="settings-section"><h3>{t('app_settings')}</h3><AppSettings {locale} active={settingsOpen} onStatus={(code, state, preferences, readyGeneration) => { appSettingsCode = code; releaseState = state; releasePreferences = preferences; readyReleaseGeneration = readyGeneration; }} /></section>{/if}
    {#if linux && selectedPeer}
      <section class="settings-section">
        <h3>{t('inbound_control')}</h3>
        <label><input type="checkbox" checked={selectedPeer.allowInboundControl === true}
          disabled={busy || inboundBusy || snapshot.state !== 'LOCAL'}
          onchange={e => { const allowed = e.currentTarget.checked; e.currentTarget.checked = selectedPeer.allowInboundControl === true; void setInboundControl(allowed); }} /> {t('inbound_allow').replace('{device}', () => selectedPeer.alias)}</label>
        <p>{t(snapshot.state === 'LOCAL' ? 'inbound_permission' : 'inbound_disconnect_first')}</p>
        {#if inboundFailed}<p role="alert">{t('inbound_failed')}</p>{/if}
      </section>
    {/if}
    <section class="settings-section"><label class="language-setting">{t('language')}<select bind:value={locale}><option value="ko">한국어</option><option value="en">English</option></select></label>{#if trayLocaleFailed}<p role="status">{t('tray_locale_failed')}</p>{/if}</section>
  </div>
  <div class="dlg-foot"><button class="primary" onclick={() => settingsDlg.close()}>{t('close')}</button></div>
</dialog>
<dialog bind:this={updatesDlg} aria-labelledby="update-settings-title" onclose={() => { updatesOpen = false; restoreDialogFocus(); }}>
  <WindowTitlebar {locale} version={windowVersion} maximised={windowMaximised} focused={windowFocused} ready={!!windowRuntime} action={windowAction} />
  {#if updatesOpen}<UpdateSettings ubuntu={linux} bridge={updateSettingsBridge} peers={snapshot.peers} initialPeer={selected} {inputBusy} {locale} progress={localizedUpdateNotice} />{/if}
  <div class="dlg-foot"><button class="primary" onclick={() => updatesDlg.close()}>{t('close')}</button></div>
</dialog>
<dialog bind:this={diagnosticsDlg} aria-labelledby="diagnostics-title" onclose={restoreDialogFocus}>
  <WindowTitlebar {locale} version={windowVersion} maximised={windowMaximised} focused={windowFocused} ready={!!windowRuntime} action={windowAction} />
  <div class="dlg-head"><h2 id="diagnostics-title">{t('diag_title')}</h2><p>{t('diag_help')}</p></div>
  <div class="dlg-body">
    <div class="pair-actions">
      <button class="primary" disabled={diagBusy || !diagnosticsBridge || ['SAVING','PENDING'].includes(diagnostics.collection?.state)} onclick={() => runDiagnostics('collect')}>{t(['SAVING','PENDING'].includes(diagnostics.collection?.state) ? 'diag_collecting' : 'diag_save')}</button>
      <button disabled={diagBusy || !diagnosticsBridge} onclick={() => runDiagnostics('open')}>{t('diag_open')}</button>
    </div>
    <p role="status">{#if !diagAction && diagnostics.collection?.localSaved && !['pending','collected','local_only','partial'].includes(diagnostics.code)}{t('diag_local_saved')} {/if}{diagAction ? t('diag_busy') : diagNotice ? t(diagNotice) : diagnostics.code !== 'ok' ? t('diag_' + diagnostics.code) : ''}</p>
    {#if diagFolderFailed}<p role="alert">{t('diag_open_failed')}</p>{/if}
  </div>
  <div class="dlg-foot"><button class="primary" onclick={() => diagnosticsDlg.close()}>{t('close')}</button></div>
</dialog>
<dialog class="device-files-dialog" bind:this={deviceDirectoryDlg} aria-labelledby="device-directory-title" onclose={() => { if (!deviceDirectoryDlg?.open) { deviceDirectoryOpen = false; restoreDialogFocus(); } }}>
  <WindowTitlebar {locale} version={windowVersion} maximised={windowMaximised} focused={windowFocused} ready={!!windowRuntime} action={windowAction} />
  {#if deviceDirectoryOpen}<DeviceDirectory peers={snapshot.peers} groups={deviceGroups} groupsUnavailable={deviceGroupsUnavailable} save={saveDeviceGroup}
    switchTo={switchInput} switchAllowed={canSwitchInput} activePeer={activeDirectoryPeer}
    switching={switchingInput} {requestReleasing} switchNotice={directorySwitchNotice} {previewBridge}
    profileModel={{ profiles, change: changeProfile, busy: profileBusy, status: profileStatus }}
    previewCanEdit={snapshot.state === 'LOCAL' && canSwitchInput} {t} {locale} />{/if}
  <div class="dlg-foot"><button onclick={() => deviceDirectoryDlg.close()}>{t('close')}</button></div>
</dialog>
<dialog class="device-files-dialog" bind:this={deviceFilesDlg} aria-labelledby="device-files-title" onclose={() => { if (!deviceFilesDlg?.open) { deviceFilesOpen = false; restoreDialogFocus(); } }}>
  <WindowTitlebar {locale} version={windowVersion} maximised={windowMaximised} focused={windowFocused} ready={!!windowRuntime} action={windowAction} />
  {#if deviceFilesOpen}<DeviceFiles {locale} {t} peers={snapshot.peers} groups={deviceGroups} result={{ ...fileResult, code: fileStatusUnavailable ? 'unavailable' : fileResult.code }} busy={fileBusy} run={runDeviceFile} pickBatchFolder={pickDeviceBatchFolder} defaultPeer={profileFilePeer} />{/if}
  <div class="dlg-foot"><button onclick={() => deviceFilesDlg.close()}>{t('close')}</button></div>
</dialog>
<dialog class="shelf-dialog" bind:this={shelfDlg} aria-labelledby="clipboard-shelf-title" onclose={() => { shelfOpen = false; restoreDialogFocus(); }}>
  <WindowTitlebar {locale} version={windowVersion} maximised={windowMaximised} focused={windowFocused} ready={!!windowRuntime} action={windowAction} />
  {#if shelfOpen}<ClipboardShelf bridge={shelfBridge} {t} />{/if}
  <div class="dlg-foot"><button onclick={() => shelfDlg.close()}>{t('close')}</button></div>
</dialog>
<dialog bind:this={consent} aria-labelledby="clipboard-consent-title" onclose={restoreDialogFocus}>
  <WindowTitlebar {locale} version={windowVersion} maximised={windowMaximised} focused={windowFocused} ready={!!windowRuntime} action={windowAction} />
  <div class="dlg-head"><h2 id="clipboard-consent-title">{t('clipboard')}</h2></div>
  <div class="dlg-body"><p>{linux ? (locale === 'ko' ? '선택한 기기와 이후 복사하는 텍스트·PNG 이미지를 공유할까요?' : 'Share newly copied text and PNG images with the selected device?') : t('clipboard_consent')}</p></div>
  <div class="dlg-foot"><button onclick={()=>consent.close()}>{t('cancel')}</button><button onclick={()=>{consent.close();void setClipboard(consentPeer,true);}}>{t('clipboard_enable')}</button></div>
</dialog>
<dialog bind:this={pairingDlg} aria-labelledby="pair-title" onclose={restoreDialogFocus}>
  <WindowTitlebar {locale} version={windowVersion} maximised={windowMaximised} focused={windowFocused} ready={!!windowRuntime} action={windowAction} />
  <div class="dlg-head"><h2 id="pair-title">{t('pairingTitle')}</h2><p>{t('pairingHelp')}</p></div>
  <div class="dlg-body">
  {#if canDisconnect}<p role="status">{t('pairingLocked')}</p>{/if}
  {#if pairing.pin}<p class="pin-display" role="status">{pairing.pin}</p>{/if}
  <div class="pair-actions">
    <button disabled={!canPair} onclick={() => runPair('invite')}>{t('createPIN')}</button>
    <button disabled={!canPair} onclick={() => runPair('search')}>{t('findDevice')}</button>
    <button disabled={pairBusy || !pairing.job} onclick={() => runPair('cancel')}>{t('cancelPair')}</button>
  </div>
  {#if pairing.candidates.length}
    <label class="peer-select">{t('nearby')}<select bind:value={candidate} disabled={!canPair}>{#each pairing.candidates as item, index (item.id)}<option value={item.id}>{t('nearbyDevice')} {index + 1}</option>{/each}</select></label>
    <label class="peer-select">{t('enterPIN')}<input bind:value={pinInput} maxlength="6" inputmode="numeric" autocomplete="one-time-code" disabled={!canPair} /></label>
    <button disabled={!canPair || !candidate || !/^\d{6}$/.test(pinInput)} onclick={() => runPair('join')}>{t('joinPIN')}</button>
  {/if}
  <p role="status">{t(pairNotice || pairing.code)}</p>
  </div>
  <div class="dlg-foot"><button class="primary" onclick={() => pairingDlg.close()}>{t('close')}</button></div>
</dialog>
<style>
  :global(body) { padding-top:48px; }
  .sr-only { position:absolute; width:1px; height:1px; margin:-1px; padding:0; overflow:hidden; clip-path:inset(50%); white-space:nowrap; }
  .workspace { max-width:1120px; padding:24px 28px; }
  .workspace-toolbar { display:flex; align-items:center; justify-content:space-between; gap:16px; margin-bottom:20px; }
  .device-controls, .connection-controls { display:flex; align-items:center; gap:8px; min-width:0; }
  .device-controls { flex-wrap:wrap; }
  .connection-controls { flex-shrink:0; }
  .device-select { display:flex; align-items:center; gap:10px; color:var(--muted); font-size:13px; }
  .device-select select { width:160px; font-size:14px; min-width:0; }
  .workspace button { font-size:14px; min-height:36px; padding:8px 12px; }
  .workspace .icon-button { width:36px; padding:0; flex-shrink:0; }
  .add-device { white-space:nowrap; }
  .connection { gap:7px; font-size:13px; margin-inline-end:8px; }
  .status-dot { width:8px; height:8px; }
  .workspace-canvas { padding:16px 24px; min-height:0; background:#1d2027; border-color:#30343e; border-radius:16px; }
  .workspace-canvas::before { display:none; }
  .screens { gap:clamp(8px, 1.7vw, 20px); padding-block:42px; }
  .input-permission + .screens { padding-block-start:24px; }
  .screens.vertical { flex-direction:column; gap:8px; padding-block:12px; }
  .screens.vertical .screen { width: min(85%, 285px); }
  .screens.vertical .input-indicator { flex:0 0 auto; flex-direction:row; gap:8px; }
  .vertical-direction { font-size:24px; line-height:1; }
  .screen { width:42%; max-width:365px; }
  .screen-content { gap:8px; }
  .monitor-overlap { position:absolute; inset:7% 4% 23%; pointer-events:none; opacity:.65; }
  .monitor-overlap.confirmed { opacity:1; }
  .monitor-overlap span { position:absolute; background:#bda2ff; border-radius:8px; box-shadow:0 0 6px #a77cff88; }
  .monitor-overlap [data-edge=LEFT], .monitor-overlap [data-edge=RIGHT] { top:var(--band-start); height:var(--band-size); width:4px; }
  .monitor-overlap [data-edge=TOP], .monitor-overlap [data-edge=BOTTOM] { left:var(--band-start); width:var(--band-size); height:4px; }
  .monitor-overlap [data-edge=LEFT] { left:0; }
  .monitor-overlap [data-edge=RIGHT] { right:0; }
  .monitor-overlap [data-edge=TOP] { top:0; }
  .monitor-overlap [data-edge=BOTTOM] { bottom:0; }
  .screen-content strong { font-size:32px; font-weight:600; }
  .screen-content span { font-size:13px; color:var(--muted); }
  .input-permission { display:flex; align-items:center; gap:10px; margin:0; padding:10px 14px; background:#382e21; border:1px solid #88673b; color:#ffe3b5; border-radius:8px; font-size:14px; }
  .connection-progress { background:#212731; border-color:#4a5567; color:#e3e9f5; }
  .input-permission :global(.icon) { flex-shrink:0; }
  .input-indicator { flex:0 0 90px; min-width:0; display:flex; flex-direction:column; align-items:center; justify-content:center; gap:5px; text-align:center; font-size:12px; color:var(--muted); overflow-wrap:anywhere; }
  .input-indicator.active { color:#d1b6ff; }
  .input-indicator.active :global(.icon) { filter:brightness(0) saturate(100%) invert(70%) sepia(42%) saturate(624%) hue-rotate(213deg) brightness(107%); }
  .workspace-actions { display:flex; align-items:center; justify-content:space-between; gap:16px; margin-top:16px; padding:8px 0; }
  .clipboard-control { display:flex; align-items:center; gap:10px; min-width:0; }
  .clipboard-label { font-size:14px; font-weight:600; white-space:nowrap; }
  .utility-state { font-size:12px; }
  .clipboard-control .switch { flex:0 0 50px; width:50px; margin:0; padding:0; min-height:36px; height:36px; }
  .switch::before { width:42px; height:26px; top:5px; }
  .switch span { width:20px; height:20px; top:8px; }
  .switch[aria-checked=true] span { transform:translateX(16px); }
  .utility-actions { display:flex; align-items:center; flex-wrap:wrap; gap:8px; }
  .file-request-count { min-width: 18px; padding: 1px 3px; color: #24113c; background: #d1b6ff; border-radius: 10px; font-size: 11px; }
  .device-files-dialog, .shelf-dialog { width:min(560px, calc(100vw - 32px)); }
  .utility-actions button { border-color:transparent; background:transparent; color:#c5c8d4; }
  .utility-actions button:hover { background:#292d36; }
  .transfer-notice, .release-notice { font-size:13px; margin-top:8px; }
  .clipboard-access { display:flex; flex-wrap:wrap; align-items:center; gap:8px 14px; margin-top:8px; font-size:13px; color:var(--muted); }
  .clipboard-access [role="status"] { display:flex; flex-wrap:wrap; gap:4px 14px; }
  .clipboard-access p { flex-basis:100%; margin:0; }
  .clipboard-access button { min-height:30px; padding:3px 8px; font-size:inherit; }
  .empty-workspace { display:flex; align-items:center; justify-content:center; flex-direction:column; gap:12px; min-height:200px; text-align:center; }
  .empty-workspace h2 { font-size:20px; margin:0; }
  .empty-workspace ol { margin:0; padding-left:20px; font-size:14px; line-height:1.8; text-align:left; max-width:440px; }
  .workspace-settings { width:min(560px,calc(100vw - 32px)); max-height:calc(100dvh - 80px); }
  .settings-heading { display:flex; align-items:center; justify-content:space-between; gap:16px; }
  .settings-heading span { font-size:12px; color:var(--muted); }
  .settings-body { max-height:calc(100dvh - 220px); padding-block:0; }
  .settings-section { padding:18px 0; }
  .settings-section + .settings-section { border-top:1px solid var(--line); }
  .settings-section h3 { font-size:14px; font-weight:600; margin:0 0 12px; }
  .settings-section p { font-size:12px; margin-top:8px; }
  .settings-section :global(.keyboard-panel) { margin:0; }
  .placement-settings { display:flex; align-items:center; flex-wrap:wrap; gap:12px; }
  .placement-settings button { padding:8px 12px; font-size:13px; }
  .language-setting { display:flex; align-items:center; justify-content:space-between; gap:16px; font-size:14px; }
  .language-setting select { min-width:150px; }
  @media (max-width:820px) {
    .workspace { padding:16px; }
    .workspace-toolbar { gap:10px; margin-bottom:16px; }
    .device-select { gap:6px; font-size:12px; }
    .device-select select { width:125px; }
    .connection { margin-inline-end:0; }
    .workspace-canvas { padding:14px 16px; }
    .screens { padding-block:28px; }
    .input-permission + .screens { padding-block-start:18px; }
    .input-indicator { flex-basis:74px; }
    .screen-content strong { font-size:24px; }
    .utility-actions { gap:2px; }
    .workspace-actions { gap:8px; }
  }
  @media (max-width:650px) {
    .workspace-toolbar, .workspace-actions { flex-wrap:wrap; }
    .connection-controls, .utility-actions { margin-inline-start:auto; }
  }
  .peer-select { display:flex; align-items:center; gap:20px; margin:20px 0; flex-wrap:wrap; }
  .peer-select select, .peer-select input { min-width:min(220px,100%); max-width:100%; }
  .peer-name { max-width:100%; overflow:hidden; text-overflow:ellipsis; white-space:nowrap; }
  .fault-banner { font-size:14px; }
  .pin-display { font: 600 clamp(28px, 6vw, 42px)/1.2 ui-monospace, Consolas, monospace; letter-spacing: 0.3em; text-indent: 0.3em; text-align:center; margin: 12px 0 4px; max-width: 100%; overflow-wrap: anywhere; }
</style>
