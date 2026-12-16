<script>
  import * as services from './workspace-services.js';
  import { shortcutTarget } from './switch-layout.js';
  import { onMount, tick } from 'svelte';
  import { inputMaintenanceNotice, inputSetupNotice } from './input-maintenance-notice.js';
  import UpdateSettings from './UpdateSettings.svelte';
  import PackageUpdate from './PackageUpdate.svelte';
  import AppSettings from './AppSettings.svelte';
  import { emptyAppSettings } from './app-settings-bridge.js';
  import DeviceFiles from './DeviceFiles.svelte';
  import DeviceDirectory from './DeviceDirectory.svelte';
  import { workspaceInputDefault, deviceName, workspaceTargets } from './workspace-profiles.js';
  import ClipboardShelf from './ClipboardShelf.svelte';
  import KeyboardPanel from './KeyboardPanel.svelte';
  import { createAppOpenBridge } from './app-open-bridge.js';
  import { createUIReplacementBridge, emptyUIReplacement } from './ui-replacement-bridge.js';
  import { createUpdateSettingsBridge } from './update-settings-bridge.js';
  import Icon from './Icon.svelte';
  import ConnectionToolbar from './ConnectionToolbar.svelte';
  import DeviceCanvas from './DeviceCanvas.svelte';
  import RecoveryBanner from './RecoveryBanner.svelte';
  import NetworkRecovery from './NetworkRecovery.svelte';
  let confirmNetwork = $state.raw();
  import WorkspaceActions from './WorkspaceActions.svelte';
  import ClipboardStatus from './ClipboardStatus.svelte';

  import WindowTitlebar from './WindowTitlebar.svelte';
  import { createBridge } from './bridge.js';
  import { workspaceUpdateNotice, workspaceUpdatePhase } from './update-progress.js';
  import { createClipboardBridge, clipboardAccessNeedsApproval, clipboardTransferLabelKey } from './clipboard-bridge.js';
  import { createPairingBridge, pairingStatusKey } from './pairing-bridge.js';
  import { createLayoutBridge } from './layout-bridge.js';
  import MonitorBoundary from './MonitorBoundary.svelte';
  import EdgeOverlap from './EdgeOverlap.svelte';
  import { overlapNotice, validOverlap } from './edge-overlap.js';
  import { createLayoutController, hasSavedLayout } from './layout-controller.js';
  import { migrationSummary } from './migration-summary.js';
  import { createDiagnosticsBridge, diagnosticNoticeCode } from './diagnostics-bridge.js';
  import { languageNames, resolveLocale } from './locales.js';
  import { nativeText } from './native-i18n.js';
  import { createOperationGate } from './operation-gate.js';
  import { createPairingController } from './pairing-controller.js';
  import { createWorkspacePoll, createPollLanes, workspaceCadence, workspacePeerSelection } from './workspace-poll.js';
  import { inputSwitchInProgress, inputSwitchNotice, readInputSwitchStatus } from './input-switch-status.js';
  import { createTrayLocaleSync } from './tray-locale.js';
  import { workspaceConnectionBadge, workspaceConnectionNotice, workspaceDisplaySnapshot, workspaceInputDisplay, workspacePlacementNotice } from './workspace-input.js';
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
  let previousScope = $state('');
  let readScope, readLimit, saveLimit;
  let ceiling = $state(''), savingLimit = $state(false), limitFailed = $state(false);
  async function updateLimit(value) {
    if (savingLimit) return;
    const request = scopeRequest;
    savingLimit = true;
    try {
      if (!await saveLimit(consentPeer,value)) throw new Error();
      if (request === scopeRequest) { ceiling = value; limitFailed = false; }
    } catch { if (request === scopeRequest) limitFailed = true; }
    finally { savingLimit = false; }
  }
  let scopeRequest = 0;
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
  let recoveryNames = $state.raw();
  let migrationCheck = $state.raw();
  let migrationResult = $state.raw();
  let migrationBusy = $state(false);
  let migrationRun = 0;
  async function checkMigration() {
    if (migrationBusy || !migrationCheck || disposed) return;
    const run = ++migrationRun;
    migrationBusy = true;
    try {
      const value = await migrationCheck();
      if (!disposed && run === migrationRun) migrationResult = value ?? {};
    } catch {
      if (!disposed && run === migrationRun) migrationResult = {};
    } finally {
      if (!disposed && run === migrationRun) migrationBusy = false;
    }
  }
  let updateSettingsBridge = $state.raw();
  let appOpenBridge = $state.raw();
  let updatesDlg;
  let settingsDlg;
  let monitorBridge = $state.raw();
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
  let shortcuts = $state.raw({keys:{}, code:''});
  let shortcutSave = $state.raw();
  let shortcutNotice = $state('');
  let noticeTimer;
  function shortcutMessage(key) {
    shortcutNotice = key;
    clearTimeout(noticeTimer);
    noticeTimer = setTimeout(() => shortcutNotice = '',4500);
  }
  function activateShortcut(target) {
    if (disposed || !canSwitchInput) return;
    const peer = shortcutTarget(target,snapshot.peers,shortcuts.keys);
    if (peer === 'LOCAL') {
      if (canDisconnect) void run('disconnect');
    } else if (!peer) shortcutMessage('keys_unavailable');
    else if (!document.querySelector('dialog[open]') || deviceDirectoryOpen) {
      void switchInput(peer).then(() => { if (!disposed && directorySwitchNotice) shortcutMessage('keys_failed_switch'); });
    }
  }
  let previewBridge = $state.raw();
  let profiles = $state.raw();
  let profileBusy = $state(false);
  let profileStatus = $state('');
  let profileBridge;
  let profileDigest = $state('');
  let pendingInputDefault = false;
  const displayPeers = $derived(snapshot.peers.map(p => ({...p,alias:deviceName(p,profiles)})));
  const profileFilePeer = $derived(workspaceTargets(profiles)?.filePeer ?? '');

  function applyProfileInput(value) {
    if (!pendingInputDefault || busy || inputBusy || switchBusy || pairing.job) return;
    const preferred = workspaceInputDefault(value, profiles);
    if (preferred === undefined) return;
    if (preferred) selected = preferred;
    pendingInputDefault = false;
  }

  async function changeProfile(action, mode, space) {
    if (disposed || profileBusy) return;
    profileBusy = true;
    profileStatus = '';
    try {
      const result = await profileBridge[action](mode, space);
      if (disposed) return;
      if (result?.code === 'ok') {
        const changed = result.profiles.active !== profiles?.active ||
          workspaceTargets(result.profiles)?.inputPeer !== workspaceTargets(profiles)?.inputPeer;
        profiles = result.profiles;
        profileDigest = result.digest ?? '';
        if (changed) {
          pendingInputDefault = true;
          applyProfileInput(snapshot);
        }
        if (['save','remove','backup','restore'].includes(action)) profileStatus = 'saved';
        return true;
      } else {
        profileStatus = ['stale_peer','invalid'].includes(result?.code) ? result.code : 'unavailable';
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
        ...result.transfers, batch: result.transfers.batch ?? fileResult.transfers?.batch, queue: result.transfers.queue ?? fileResult.transfers?.queue,
        history: fileResult.transfers?.history, historyUnavailable: fileResult.transfers?.historyUnavailable,
      } : fileResult.transfers };
      return result?.code;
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
  let quickFilePeer = $state('');
  let shelfOffers = $state.raw([]);
  let readingOffers = false;
  async function pollOffers() {
    if (disposed || readingOffers || !shelfBridge) return;
    if (!snapshot.peers.length) { shelfOffers = []; return; }
    readingOffers = true;
    try {
      const offers = await shelfBridge.offers();
      if (!disposed) shelfOffers = offers ?? [];
    } catch { shelfOffers = []; }
    finally { readingOffers = false; }
  }
  async function quickAction(action, id) {
    const target = snapshot.peers.find(p => p.fingerprint === id);
    shelfDlg.close();
    await tick();
    if (disposed) return;
    if (action === 'files' && target?.deviceFiles) {
      quickFilePeer = id;
      await openDeviceFiles();
    } else if (action === 'disconnect' && canDisconnect && canSwitchInput) {
      await run('disconnect');
    } else if (action === 'connect' && target?.online) await switchInput(target);
  }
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
  let aboutDlg = $state.raw();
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
  const displaySnapshot = $derived(workspaceDisplaySnapshot(snapshot, selectedPeer));
  const inputDisplay = $derived(workspaceInputDisplay(displaySnapshot, selectedPeer, shownEdge));
  const switchBusy = $derived(inputSwitchInProgress(snapshot.inputSwitch));
  const switchNotice = $derived(inputSwitchNotice(displaySnapshot.inputSwitch));
  const switchTarget = $derived(snapshot.peers.find(p => p.fingerprint === snapshot.inputSwitch?.target)?.alias);
  const canRetryPermission = $derived(linux && snapshot.inputPermissionExpired && !!selectedPeer && selectedPeer.alias === snapshot.peerAlias);
  const progressNotice = $derived(workspaceConnectionNotice(displaySnapshot, inputDisplay, canRetryPermission, !!selectedPeer));
  const updatePhase = $derived(workspaceUpdatePhase(snapshot));
  const updateNotice = $derived(workspaceUpdateNotice(snapshot));
  const localizedUpdateNotice = $derived(updateNotice ? t(updateNotice).replace('{device}', () => inputDisplay.platform || peerName) : '');
  const connectionBadge = $derived(workspaceConnectionBadge(displaySnapshot, inputDisplay, canRetryPermission));
  const savedOverlap = $derived(shownEdge && validOverlap(layout.overlap) ? layout.overlap : null);
  const placementNotice = $derived(overlapNotice(shownEdge, savedOverlap, selectedPeer) || workspacePlacementNotice(shownEdge, selectedPeer));
  const connectionNotice = $derived(snapshot.state !== 'CONNECTED' && placementNotice &&
    (!progressNotice || progressNotice === 'workspace_peer_waiting') ? placementNotice : progressNotice);
  const localPlatform = linux ? 'Ubuntu' : 'Windows';
  const peerName = $derived(snapshot.peerAlias || selectedPeer?.alias || '—');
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
        if (action === 'open') {
          diagFolderFailed = value.code !== 'ok';
          return;
        }
        diagnostics = value;
        if (action === 'collect' || action === 'status' && value.collection) {
          diagNotice = 'diag_' + diagnosticNoticeCode(value);
          if (action === 'collect') diagFolderFailed = false;
        }
      } finally { if (!disposed) diagAction = false; }
    }, background);
  }
  async function setClipboard(peer,enable) {
    if (!clipboardBridge || clipBusy || disposed) return;
    await clipboardOperation(async () => {
      if (disposed) return;
      const value=await (enable === 'session' ? clipboardBridge.sessionText(peer) :
        typeof enable === 'string' ? clipboardBridge.restricted(peer,enable) : clipboardBridge.set(peer,enable));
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
    previousScope = '';
    const request = ++scopeRequest;
    ceiling = '';
    limitFailed = false;
    readLimit?.(consentPeer).then(value => {
      if (!disposed && request === scopeRequest) ceiling = value;
    }).catch(() => { if (request === scopeRequest) limitFailed = true; });
    readScope?.(consentPeer).then(scope => {
      if (!disposed && request === scopeRequest && ['text','images','all'].includes(scope)) previousScope = scope;
    }).catch(() => {});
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
  function selectPlacement(field) {
    const edge = field.value;
    field.value = shownEdge ?? '';
    void setPlacement(edge);
  }
  async function setPlacement(edge) {
    if (!layoutController || !selectedPeer || !canPlace || edge === layout.edge) return;
    await layoutController.set(selectedPeer.fingerprint, edge);
  }
  async function setOverlap(value) {
    if (!layoutController || !selectedPeer || !canPlace) return;
    await layoutController.overlap(selectedPeer.fingerprint, value);
  }
  async function setRearm(field) {
    const distance = Number(field.value);
    field.value = String(layoutPeer === selected ? layout.rearm ?? '' : '');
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
    const lane = createPollLanes();
    function poll(force = false) {
      if (disposed) return;
      clearTimeout(timer);
      const {idle, connection, tick: interval} = workspaceCadence(snapshot.state, switchingInput, windowFocused && !document.hidden, !linux);
      lane('connection', connection, async () => {
        await run('refresh', true);
        if (disposed || !layoutController || !selected) return;
        // Selection is populated by the first snapshot. A slow layout read
        // must not delay the next connection snapshot.
        lane('layout', idle ? 8000 : 3000, () => layoutController.status(selected), force || layoutPeer !== selected);
      }, force);
      lane('clipboard', idle ? 5000 : 1500, async () => {
        if (clipBusy || !clipboardBridge) return;
        await clipboardOperation(async () => {
          if (disposed) return;
          const value = await clipboardBridge.status();
          if (!disposed) clipboard = value;
        }, true);
      }, force);
      if (pairingDlg?.open || pairing.job || force) lane('pairing', 1500, () => {
        if (!pairBusy && pairingController) return runPair('status', true);
      }, force);
      if (diagnosticsDlg?.open || ['PENDING','SAVING'].includes(diagnostics.collection?.state) || force) {
        lane('diagnostics', 1500, () => runDiagnostics('status', true), force);
      }
      lane('replacement', idle ? 5000 : 1500, pollUIReplacement, force);
      lane('files', deviceFilesOpen ? 1000 : 4000, () => pollDeviceFiles(force), force);
      lane('offers', idle ? 5000 : 1500, pollOffers, force);
      if (switchingInput) lane('switch', 250, refreshSwitchRequest);
      timer = setTimeout(poll, interval);
    }
    const wake = () => poll(true);
    const visible = () => { if (!document.hidden) wake(); };
    async function startPolling() {
      if (new URLSearchParams(location.search).get('smoke') === '1') {
        await run('refresh', true);
        const { Call } = await import(/* @vite-ignore */ '/wails/runtime.js');
        await Call.ByName('github.com/0disoft/krasis/internal/workspacehost.WorkspaceSmoke.Report', snapshot.schema ?? '', snapshot.state, snapshot.code);
        return;
      }
      window.addEventListener('focus', wake);
      window.addEventListener('online', wake);
      document.addEventListener('visibilitychange', visible);
      window.addEventListener('pageshow', wake);
      poll(true);
    }
    void (async () => {
      try {
        const { Call, Window, Events } = await import(/* @vite-ignore */ '/wails/runtime.js');
        if (disposed) return;
        const name = 'github.com/0disoft/krasis/internal/workspacehost.WorkspaceService.';
        recoveryNames = {
          offer: fp => Call.ByName(name+'OfferRecoveryName',fp),
          suggest: fp => Call.ByName(name+'SuggestedName',fp),
          features: fp => Call.ByName(name+'PeerFeatures',fp),
          speed: fp => Call.ByName(name+'PointerPercent',fp),
          setSpeed: (fp,percent) => Call.ByName(name+'SavePointerPercent',fp,percent),
          gesture: fp => Call.ByName(name+'EdgeGesture',fp),
          setGesture: (fp,value) => Call.ByName(name+'SaveEdgeGesture',fp,value),
          load: fp => Call.ByName(name+'RecoveryName',fp),
          save: (fp,host) => Call.ByName(name+'SaveRecoveryName',fp,host),
        };
        confirmNetwork = (alias, fingerprint) => Call.ByName(name+'ConfirmNetwork', alias, fingerprint);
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
          inspect: id => layoutBridge.status(id),
          move: async (id,edge) => {
            if (!canSwitchInput || snapshot.state !== 'LOCAL') return;
            const result = await workspaceOperation(async () => {
              if (disposed || snapshot.state !== 'LOCAL' || pairing.job) return;
              return layoutBridge.set(id,edge);
            });
            if (!disposed && selected === id) await layoutController.status(id);
            return result;
          },
          save: (first, second, third) => third ? Call.ByName(name+'SetFourDeviceLayout',first,second,third) : Call.ByName(name+'SetThreeDeviceLayout', first, second),
        };
        void loadDeviceGroups();
        profileBridge = services.profileBridge(Call, name);
        void changeProfile('list');
        fileBridge = services.fileBridge(Call, name, () => locale);
        monitorBridge = services.monitorBridge(Call, name);
        const shortcutStatus = Call.ByName(name+'ShelfShortcut').catch(() => 'unavailable');
        shelfBridge = {
          shortcutStatus,
          shortcut: enabled => Call.ByName(name+'SetShelfShortcut',enabled),
          labels: (id, labels) => Call.ByName(name+'ClipboardShelfLabels', id, labels),
          thumbnail: id => Call.ByName(name+'ClipboardShelfThumbnail', id),
          offer: (id, peer) => Call.ByName(name+'ClipboardShelfOffer', id, peer),
          offers: () => Call.ByName(name+'ClipboardShelfOffers'),
          decide: (peer, id, accept) => Call.ByName(name+'ClipboardShelfDecide', peer, id, accept),
          history: () => fileBridge.status(true),
          openFolder: (peer, id) => fileBridge.openFolder(peer, id),
          list: query => Call.ByName(name+'ClipboardShelfList', query),
          save: draft => Call.ByName(name+'ClipboardShelfSave', draft),
          temporary: (id,enabled) => Call.ByName(name+'ClipboardShelfTemporary',id,enabled),
          removeSelected: ids => Call.ByName(name+'ClipboardShelfDeleteSelected',ids),
          check: draft => Call.ByName(name+'ClipboardShelfCheck',draft),
          remove: id => Call.ByName(name+'ClipboardShelfDelete', id),
          copy: id => Call.ByName(name+'ClipboardShelfCopy', id),
          share: (id, peer) => Call.ByName(name+'ClipboardShelfShare', id, peer),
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
        readLimit = fp => Call.ByName(name+'ClipboardLimit',fp);
        saveLimit = (fp,value) => Call.ByName(name+'SaveClipboardLimit',fp,value);
        readScope = fp => Call.ByName(name+'ClipboardChoice',fp);
        clipboardBridge=createClipboardBridge({
          ClipboardStatus:()=>Call.ByName(name+'ClipboardStatus'),
          ClipboardRestricted:(peer,scope)=>Call.ByName(name+'ClipboardRestricted',peer,scope),
          ClipboardSessionText:peer=>Call.ByName(name+'ClipboardSessionText',peer),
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
        migrationCheck = () => Call.ByName(name+'MigrationCheck');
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
        shortcutSave = async keys => {
          try {
            const result = await Call.ByName(name+'SetInputShortcuts',keys);
            if (['ok','portal'].includes(result.code)) { shortcuts = result; return true; }
          } catch { /* keep previous bindings */ }
          shortcuts = {...shortcuts,code:'unavailable'};
          return false;
        };
        windowEvents.push(Events.On('krasis:workspace-changed', () => {
          if (!disposed) void workspacePoll.refresh(true);
        }));
        windowEvents.push(Events.On('krasis:input-shortcut', event => activateShortcut(event.data)));
        void Call.ByName(name+'InputShortcuts').then(v => {
          if (!disposed && v?.code) shortcuts=v;
        }).catch(() => { if (!disposed) shortcuts={keys:{},code:'unavailable'}; });
        await startPolling();
      } catch { if (!disposed) error = 'unavailable'; }
    })();
    return () => { disposed = true; window.removeEventListener('focus', wake); window.removeEventListener('online', wake); document.removeEventListener('visibilitychange',visible); window.removeEventListener('pageshow',wake); clearTimeout(noticeTimer); clearTimeout(timer); windowEvents.forEach(off => off()); };
  });
  $effect(() => {
    document.documentElement.lang = locale;
    try { localStorage.setItem('krasis.workspace.locale', locale); } catch {}
    if (syncTrayLocale) void syncTrayLocale(locale);
  });
</script>

<WindowTitlebar {locale} version={windowVersion} maximised={windowMaximised} focused={windowFocused} ready={!!windowRuntime} action={windowAction} />
<main class="workspace">
  <h1 class="sr-only">{t('workspace')}</h1>
  <ConnectionToolbar {displayPeers} {t} {locale} {linux} {snapshot} {busy} {switchBusy} bind:selected {selectedPeer} {appOpenBridge}
    onSelection={() => { pendingInputDefault = false; }} addDevice={() => openDialog(pairingDlg)} {connectionBadge} available={!!bridge}
    {run} pairingBusy={!!pairing.job} {placementNotice} {canRetryPermission} {canDisconnect} />
  {#snippet networkNotice()}
  {#if snapshot.listenerStage === "address_listener_bind_failed" && selectedPeer && selectedPeer.alias === snapshot.peerAlias && confirmNetwork}
    {#key selectedPeer.fingerprint}<NetworkRecovery peer={selectedPeer} {t} confirm={confirmNetwork} {busy} />{/key}
  {/if}
  {/snippet}
  <RecoveryBanner {networkNotice} {shortcutNotice} layoutError={selectedPeer && layoutPeer === selected && !['ok','unconfigured'].includes(layout.code) ? layout.code : ''} {t} {locale} {linux} {linuxRecovering} {linuxRecoveryError} {error} {snapshot}
    diagnose={() => openDialog(diagnosticsDlg)} settings={() => openDialog(settingsDlg)} {maintenanceNotice}
    {uiReplacement} {uiReplacementBusy} {retryUIReplacement} {setupNotice} {busy} available={!!bridge} {refreshInput}
    {appSettingsCode} {releaseState} {updatePhase} {releasePreferences} {readyReleaseGeneration} />
  <DeviceCanvas {t} {snapshot} {connectionNotice} {inputDisplay} {canRetryPermission} {switchNotice} {switchTarget}
    {peerName} {localPlatform} {savedOverlap} {shownEdge} addDevice={() => openDialog(pairingDlg)} />
  <ClipboardStatus {t} {clipboardEnabled} {clipboardKnown} {clipboardAlias} {clipboard} {clipBusy} {selectedPeer} {toggleClipboard}
    {canRetryClipboard} {retryClipboardPermission} {clipboardTransfer} {clipboardTransferLabel} {clipNotice} bind:clipError />
  <WorkspaceActions {t} {incomingFileCount} devicesReady={!!deviceGroupsBridge}
    filesReady={!!fileBridge} offerCount={shelfOffers.length} shelfReady={!!shelfBridge} {openDeviceDirectory} {openDeviceFiles} {openShelf} {openUpdates}
    updatePending={readyReleaseGeneration > 0 || ['AVAILABLE','READY'].includes(releaseState) || ['WAITING_SAFE_APPLY','WAITING_SAFE_RESTART'].includes(updatePhase)}
    diagnose={() => openDialog(diagnosticsDlg)} settings={() => openDialog(settingsDlg)} about={() => openDialog(aboutDlg)} />
</main>
<dialog bind:this={aboutDlg} aria-labelledby="about-title" onclose={restoreDialogFocus}>
  <div class="dlg-head"><h2 id="about-title">{t('about_app')}</h2></div>
  <div class="dlg-body"><strong>Krasis {windowVersion}</strong> · {localPlatform}<p>{t('about_description')}</p></div>
  <div class="dlg-foot"><button class="primary" onclick={() => aboutDlg.close()}>{t('close')}</button></div>
</dialog>
<dialog class="workspace-settings" bind:this={settingsDlg} aria-labelledby="workspace-settings-title" onclose={() => { settingsOpen = false; restoreDialogFocus(); }}>
  <WindowTitlebar {locale} version={windowVersion} maximised={windowMaximised} focused={windowFocused} ready={!!windowRuntime} action={windowAction} />
  <div class="dlg-head settings-heading"><h2 id="workspace-settings-title">{t('settings')}</h2><span>Krasis {windowVersion}</span></div>
  <div class="dlg-body settings-body">
    <section class="settings-section">
      <h3>{t('placement_settings')}</h3>
      <div class="placement-settings">
        {#if layout.verticalAvailable}
          <label class="rearm-field">{t('placementReady')}
            <select disabled={!canPlace} value={shownEdge ?? ''} onchange={e => selectPlacement(e.currentTarget)}>
              <option value="" disabled>—</option><option value="LEFT">{t('left')}</option><option value="RIGHT">{t('right')}</option>
              <option value="TOP">{t('above')}</option><option value="BOTTOM">{t('below')}</option>
            </select>
          </label>
        {:else}
          <button disabled={!canPlace} onclick={swap}><Icon name="arrows-left-right" size={18} />{t('swap')}</button>
        {/if}
        <label class="rearm-field">{t('rearm')}<select disabled={!canPlace} value={layoutPeer === selected ? layout.rearm ?? '' : ''} onchange={e => setRearm(e.currentTarget)}><option value="" disabled>—</option>{#each [32,64,128] as value}<option {value}>{value}px</option>{/each}</select></label>
      </div>
      {#if settingsOpen && monitorBridge && shownEdge}
        {#key shownEdge}
          <MonitorBoundary bridge={monitorBridge} edge={shownEdge} disabled={!canPlace} {t} />
        {/key}
      {/if}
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
    <section class="settings-section">
      <h3>{t('app_settings')}</h3>
      {#if linux}
        {#if settingsOpen}<PackageUpdate {locale} settings />{/if}
      {:else}
        <AppSettings {locale} active={settingsOpen} onStatus={(code, state, preferences, readyGeneration) => { appSettingsCode = code; releaseState = state; releasePreferences = preferences; readyReleaseGeneration = readyGeneration; }} />
      {/if}
    </section>
    <section class="settings-section"><label class="language-setting">{t('language')}<select bind:value={locale}>{#each Object.entries(languageNames) as [code, label]}<option value={code} lang={code}>{label}</option>{/each}</select></label>{#if trayLocaleFailed}<p role="status">{t('tray_locale_failed')}</p>{/if}</section>
  </div>
  <div class="dlg-foot"><button class="primary" onclick={() => settingsDlg.close()}>{t('close')}</button></div>
</dialog>
<dialog bind:this={updatesDlg} aria-labelledby="update-settings-title" onclose={() => { updatesOpen = false; restoreDialogFocus(); }}>
  <WindowTitlebar {locale} version={windowVersion} maximised={windowMaximised} focused={windowFocused} ready={!!windowRuntime} action={windowAction} />
  {#if updatesOpen}<UpdateSettings ubuntu={linux} bridge={updateSettingsBridge} peers={snapshot.peers} initialPeer={selected} {inputBusy} {locale} progress={localizedUpdateNotice} />{/if}
  <div class="dlg-foot"><button class="primary" onclick={() => updatesDlg.close()}>{t('close')}</button></div>
</dialog>
<dialog bind:this={diagnosticsDlg} aria-labelledby="diagnostics-title" onclose={() => { migrationRun++; migrationBusy = false; migrationResult = undefined; restoreDialogFocus(); }}>
  <WindowTitlebar {locale} version={windowVersion} maximised={windowMaximised} focused={windowFocused} ready={!!windowRuntime} action={windowAction} />
  <div class="dlg-head"><h2 id="diagnostics-title">{t('diag_title')}</h2><p>{t('diag_help')}</p></div>
  <div class="dlg-body">
    <div class="pair-actions">
      <button class="primary" disabled={diagBusy || !diagnosticsBridge || ['SAVING','PENDING'].includes(diagnostics.collection?.state)} onclick={() => runDiagnostics('collect')}>{t(['SAVING','PENDING'].includes(diagnostics.collection?.state) ? 'diag_collecting' : 'diag_save')}</button>
      <button disabled={diagBusy || !diagnosticsBridge} onclick={() => runDiagnostics('open')}>{t('diag_open')}</button>
    </div>
    <p role="status">{#if !diagAction && diagnostics.collection?.localSaved && !['pending','collected','local_only','partial'].includes(diagnosticNoticeCode(diagnostics))}{t('diag_local_saved')} {/if}{diagAction ? t('diag_busy') : diagNotice ? t(diagNotice) : diagnostics.code !== 'ok' ? t('diag_' + diagnostics.code) : ''}</p>
    <button disabled={migrationBusy || !migrationCheck} onclick={checkMigration}>{t('migration_check')}</button>
    <p role="status">{migrationBusy ? t('diag_busy') : migrationResult ? migrationSummary(migrationResult, t) : ''}</p>
    {#if diagFolderFailed}<p role="alert">{t('diag_open_failed')}</p>{/if}
  </div>
  <div class="dlg-foot"><button class="primary" onclick={() => diagnosticsDlg.close()}>{t('close')}</button></div>
</dialog>
<dialog class="device-files-dialog" bind:this={deviceDirectoryDlg} aria-labelledby="device-directory-title" onclose={() => { if (!deviceDirectoryDlg?.open) { deviceDirectoryOpen = false; restoreDialogFocus(); } }}>
  <WindowTitlebar {locale} version={windowVersion} maximised={windowMaximised} focused={windowFocused} ready={!!windowRuntime} action={windowAction} />
  {#if deviceDirectoryOpen}<DeviceDirectory {recoveryNames} {displayPeers} shortcutModel={{...shortcuts,save:shortcutSave}} {clipboard} inspect={updateSettingsBridge?.status} peers={snapshot.peers} groups={deviceGroups} groupsUnavailable={deviceGroupsUnavailable} groupsLoading={deviceGroupsLoading} save={saveDeviceGroup}
    switchTo={switchInput} switchAllowed={canSwitchInput} activePeer={activeDirectoryPeer}
    switching={switchingInput} {requestReleasing} switchNotice={directorySwitchNotice} {previewBridge}
    profileModel={{ profiles, digest:profileDigest, preview:() => profileBridge.preview(), change: changeProfile, busy: profileBusy, status: profileStatus }}
    previewCanEdit={snapshot.state === 'LOCAL' && canSwitchInput} {t} {locale} />{/if}
  <div class="dlg-foot"><button onclick={() => deviceDirectoryDlg.close()}>{t('close')}</button></div>
</dialog>
<dialog class="device-files-dialog" bind:this={deviceFilesDlg} aria-labelledby="device-files-title" onclose={() => { if (!deviceFilesDlg?.open) { deviceFilesOpen = false; quickFilePeer = ''; restoreDialogFocus(); } }}>
  <WindowTitlebar {locale} version={windowVersion} maximised={windowMaximised} focused={windowFocused} ready={!!windowRuntime} action={windowAction} />
  {#if deviceFilesOpen}<DeviceFiles {locale} {t} {fileBridge} peers={displayPeers} result={{ ...fileResult, code: fileStatusUnavailable ? 'unavailable' : fileResult.code }} busy={fileBusy} run={runDeviceFile} pickBatchFolder={pickDeviceBatchFolder} defaultPeer={quickFilePeer || profileFilePeer} />{/if}
  <div class="dlg-foot"><button onclick={() => deviceFilesDlg.close()}>{t('close')}</button></div>
</dialog>
<dialog class="shelf-dialog" bind:this={shelfDlg} aria-labelledby="clipboard-shelf-title" onclose={() => { shelfOpen = false; restoreDialogFocus(); }}>
  <WindowTitlebar {locale} version={windowVersion} maximised={windowMaximised} focused={windowFocused} ready={!!windowRuntime} action={windowAction} />
  {#if shelfOpen}<ClipboardShelf textOnly={clipboard?.textOnly || clipboard?.scope==='text'} bridge={shelfBridge} {t} {quickAction} {canSwitchInput} {canDisconnect} peers={displayPeers} offers={shelfOffers} {pollOffers} peer={clipboardEnabled ? clipboard.peer : ''} alias={clipboardAlias} />{/if}
  <div class="dlg-foot"><button onclick={() => shelfDlg.close()}>{t('close')}</button></div>
</dialog>
<dialog bind:this={consent} aria-labelledby="clipboard-consent-title" onclose={restoreDialogFocus}>
  <WindowTitlebar {locale} version={windowVersion} maximised={windowMaximised} focused={windowFocused} ready={!!windowRuntime} action={windowAction} />
  <div class="dlg-head"><h2 id="clipboard-consent-title">{t('clipboard')}</h2></div>
  <div class="dlg-body">
    {#if previousScope}
      <p>{t('last_scope')} · {t(previousScope === 'text' ? 'clipboard_saved_text' : previousScope === 'images' ? 'clipboard_saved_images' : 'clipboard_all_formats')}</p>
    {/if}
    <label>{t('clipboard_ceiling')}
      <select value={ceiling} disabled={savingLimit} onchange={e => {
        const next = e.currentTarget.value;
        e.currentTarget.value = ceiling;
        void updateLimit(next);
      }}>
        {#if !ceiling}<option disabled value="">—</option>{/if}
        <option value="text">{t('clipboard_saved_text')}</option>
        <option value="images">{t('clipboard_saved_images')}</option>
        <option value="all">{t('clipboard_all_formats')}</option>
      </select>
    </label>
    {#if limitFailed}<p role="alert">{t('unavailable')}</p>{/if}
    <p>{linux ? t('clipboard_linux_consent') : t('clipboard_consent')}</p>
    <div style="display:grid;gap:8px">
      {#each [['session','clipboard_text_session'],['text','clipboard_saved_text'],['images','clipboard_saved_images'],[true,'clipboard_all_formats']] as choice}
        <button disabled={savingLimit || !(ceiling === 'all' || ceiling === choice[0] || (['text','images'].includes(ceiling) && ['text','session'].includes(choice[0])))} onclick={()=>{consent.close();void setClipboard(consentPeer,choice[0]);}}>{t(choice[1])}</button>
      {/each}
    </div>
  </div>
  <div class="dlg-foot"><button onclick={()=>consent.close()}>{t('cancel')}</button></div>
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
  <p role="status">{t(pairNotice || pairingStatusKey(pairing))}</p>
  </div>
  <div class="dlg-foot"><button class="primary" onclick={() => pairingDlg.close()}>{t('close')}</button></div>
</dialog>
<style>
  :global(body) { padding-top:48px; }
  .sr-only { position:absolute; width:1px; height:1px; margin:-1px; padding:0; overflow:hidden; clip-path:inset(50%); white-space:nowrap; }
  .workspace {
    height:calc(100dvh - 48px); max-width:1240px; padding:clamp(8px,2.5vh,20px) clamp(12px,2.4vw,28px) 8px;
    display:grid; grid-template-columns:minmax(0,1fr); grid-template-rows:auto auto minmax(110px,1fr) auto auto;
    gap:clamp(4px,1vh,10px);
  }
  .device-files-dialog, .shelf-dialog { width:min(560px, calc(100vw - 32px)); }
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
  .peer-select { display:flex; align-items:center; gap:20px; margin:20px 0; flex-wrap:wrap; }
  .peer-select select, .peer-select input { min-width:min(220px,100%); max-width:100%; }
  .pin-display { font: 600 clamp(28px, 6vw, 42px)/1.2 ui-monospace, Consolas, monospace; letter-spacing: 0.3em; text-indent: 0.3em; text-align:center; margin: 12px 0 4px; max-width: 100%; overflow-wrap: anywhere; }
</style>
