<script>
  import * as services from './workspace-services.js';
  import { shortcutTarget } from './switch-layout.js';
  import { onMount, tick, setContext } from 'svelte';
  import { createStatusHub, statusContext } from './status-hub.js';
  import { createDiagnosticsController } from './diagnostics-controller.js';
  import { createFileController } from './file-controller.js';
  import { createReplacementController } from './update-controller.js';
  import { inputMaintenanceNotice, inputSetupNotice } from './input-maintenance-notice.js';
  import UpdateSettings from './UpdateSettings.svelte';
  import AppSettings from './AppSettings.svelte';
  import { emptyAppSettings } from './app-settings-bridge.js';
  import DeviceFiles from './DeviceFiles.svelte';
  import DiagnosticOverview from './DiagnosticOverview.svelte';
  import InputCheck from './InputCheck.svelte';
  import DeviceDirectory from './DeviceDirectory.svelte';
  import { workspaceInputDefault, deviceName, workspaceTargets, rememberWorkspace, displayContext } from './workspace-profiles.js';
  import ClipboardShelf from './ClipboardShelf.svelte';
  import KeyboardPanel from './KeyboardPanel.svelte';
  import { createAppOpenBridge } from './app-open-bridge.js';
  import { createUIReplacementBridge, emptyUIReplacement } from './ui-replacement-bridge.js';

  import Icon from './Icon.svelte';
  import ConnectionToolbar from './ConnectionToolbar.svelte';
  import DeviceCards from './DeviceCards.svelte';
  import { beginReturn, observeReturn } from './device-switch.js';
  import DeviceCanvas from './DeviceCanvas.svelte';
  import RecoveryBanner from './RecoveryBanner.svelte';
  import RecoveryProgress from './RecoveryProgress.svelte';
  import NetworkRecovery from './NetworkRecovery.svelte';
  let retryNetwork = $state.raw();
  let confirmNetwork = $state.raw();
  import WorkspaceActions from './WorkspaceActions.svelte';
  import ClipboardStatus from './ClipboardStatus.svelte';

  import WindowTitlebar from './WindowTitlebar.svelte';

  import { workspaceUpdateNotice, workspaceUpdatePhase } from './update-progress.js';
  import { clipboardAccessNeedsApproval, clipboardTransferLabelKey } from './clipboard-bridge.js';
  import { createPairingBridge, pairingStatusKey } from './pairing-bridge.js';
  import { createLayoutBridge } from './layout-bridge.js';
  import MonitorBoundary from './MonitorBoundary.svelte';
  import EdgeOverlap from './EdgeOverlap.svelte';
  import { overlapNotice, validOverlap } from './edge-overlap.js';
  import { createLayoutController, hasSavedLayout } from './layout-controller.js';
  import { migrationSummary } from './migration-summary.js';
  import { diagnosticNoticeCode } from './diagnostics-bridge.js';
  import { languageNames, resolveLocale } from './locales.js';
  import { nativeText } from './native-i18n.js';
  import { createOperationGate } from './operation-gate.js';
  import { createPairingController } from './pairing-controller.js';
  import { createWorkspacePoll, createPollLanes, auxiliaryCadence, workspaceCadence, workspaceIdentity, workspacePeerSelection } from './workspace-poll.js';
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
  let localChoice = $state('');
  const identity = $derived(workspaceIdentity(snapshot));
  const activePeer = $derived(identity.active);
  const selected = $derived(workspacePeerSelection(snapshot, localChoice, identity));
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
  const diag = $state({value:{code:'unavailable',saved:false,received:false,transfer:'UNKNOWN'}, busy:false, acting:false, notice:'', folderFailed:false});
  const diagnostics = $derived(diag.value);
  const runDiagnostics = createDiagnosticsController({bridge:()=>diagnosticsBridge, active:()=>!disposed, view:diag});
  let diagnosticsDlg;
  let diagnosticsOpen = $state(false);
  let recoveryNames = $state.raw();
  let readiness = $state.raw();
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
  let shortcutSave = $state.raw(), shortcutMode = $state.raw(), shortcutLoad = $state.raw();
  let shortcutNotice = $state('');
  let noticeTimer;
  function shortcutMessage(key) {
    shortcutNotice = key;
    clearTimeout(noticeTimer);
    noticeTimer = setTimeout(() => shortcutNotice = '',4500);
  }
  function activateShortcut(target) {
    if (disposed || !inputActionsReady || ((identity.blocked || switchBusy) && target !== 'LOCAL')) return;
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
    if (preferred) localChoice = preferred;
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
        if (action === 'select') rememberWorkspace(displayContext(),profiles.active,false);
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
  let returnPlan;
  let back = $state('');
  let quickShelfPeer = $state('');
  function observeSwitch(value) {
    if (back && value.state === 'LOCAL') back = '';
    if (identity.blocked) { returnPlan = undefined; return; }
    if (!returnPlan) return;
    const next = observeReturn(returnPlan,value);
    returnPlan = next.pending;
    if (next.back) back = next.back;
    if (next.restore && canSwitchInput && !disposed) {
      shortcutMessage('switch_restoring');
      void switchInput(next.restore).then(() => {
        if (!disposed && directorySwitchNotice) shortcutMessage('keys_failed_switch');
      });
    }
  }
  async function cardAction(action,id) {
    const peer = snapshot.peers.find(p => p.fingerprint === id);
    if (!peer?.online || disposed) return;
    if (action === 'connect' && !peer.inputConnected) {
      await switchInput(peer);
      if (directorySwitchNotice) shortcutMessage('keys_failed_switch');
    } else if (action === 'files' && peer.deviceFiles && fileBridge) {
      quickFilePeer = id;
      await openDeviceFiles();
    } else if (action === 'shelf' && shelfBridge) {
      quickShelfPeer = id;
      await openShelf();
    }
  }
  async function switchInput(peer) {
    if (disposed || !canSwitchInput) return;
    directorySwitchNotice = '';
    const plan = beginReturn(snapshot,peer.fingerprint);
    returnPlan = undefined;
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
    if (value === 'ok') {
      deviceDirectoryDlg?.close();
      back = '';
      returnPlan = plan;
      observeSwitch(snapshot);
    }
    else directorySwitchNotice = value ?? 'busy';
    return value;
  }
  let deviceFilesDlg;
  let deviceFilesOpen = $state(false);
  let fileBridge = $state.raw();
  const files = $state({result:{code:'',transfers:{}}, busy:'', unavailable:false});
  const fileResult = $derived(files.result);
  const {refresh:pollDeviceFiles, run:runDeviceFile, pickFolder:pickDeviceBatchFolder} = createFileController({
    bridge:()=>fileBridge, active:()=>!disposed, detailed:()=>deviceFilesOpen, hasPeers:()=>snapshot.peers.length, view:files,
  });
  const waitingBatch = $derived(fileResult.transfers?.batch?.state === 'WAITING' && snapshot.peers.some(peer => peer.fingerprint === fileResult.transfers.batch.peer));
  const incomingFileCount = $derived((fileResult.transfers?.incoming ?? []).filter(job =>
    job.state === 'WAITING' && snapshot.peers.some(peer => peer.fingerprint === job.peer)).length + Number(waitingBatch));
  async function openDeviceFiles() {
    if (!fileBridge || !deviceFilesDlg || deviceFilesDlg.open) return;
    openDialog(deviceFilesDlg);
    deviceFilesOpen = true;
    void pollDeviceFiles(true);
    await tick();
    if (deviceFilesDlg.open) {
      const request = deviceFilesDlg.querySelector('[data-waiting-request]');
      if (request) request.focus();
      else focusFirstControl(deviceFilesDlg);
    }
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
    } else if (action === 'connect' && target?.online) {
      const code = await switchInput(target);
      if (!disposed && (code === 'outcome_unknown' || code === 'unavailable') && error !== code) {
        shortcutMessage(code);
      }
    }
  }
  async function openShelf() {
    if (!shelfBridge || !shelfDlg) return;
    if (!shelfDlg.open) {
      openDialog(shelfDlg);
    void pollOffers();
      shelfOpen = true;
      await tick();
    }
    if (shelfDlg.open) shelfDlg.querySelector('[data-shelf-search]')?.focus();
  }
  let windowsSettings = $state.raw();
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
  const replacement = $state({value:emptyUIReplacement(),busy:false});
  const {refresh:pollUIReplacement, retry:retryUIReplacement} = createReplacementController({
    bridge:()=>uiReplacementBridge, active:()=>!disposed, view:replacement,
  });
  let updatesOpen = $state(false);
  let opener = null;
  function focusFirstControl(dlg) {
    const controls = dlg?.querySelectorAll('select:not([disabled]), input:not([disabled]), summary, button:not([disabled]):not([data-window-control])') ?? [];
    [...controls].find(control => control.getClientRects().length > 0)?.focus();
  }
  function openDialog(dlg) {
    if (!dlg || dlg.open) return;
    opener = document.activeElement;
    dlg.showModal();
    if (dlg === settingsDlg) {
      settingsOpen = true;
      dlg.querySelector('.settings-body').scrollTop = 0;
      dlg.querySelector('#workspace-settings-title').focus();
      return;
    }
    if (dlg === diagnosticsDlg) { diagnosticsOpen = true; void runDiagnostics('status',true); }
    focusFirstControl(dlg);
  }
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
  let consentPeer = $state('');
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
      if (!busy && identity.blocked) void workspacePoll.refresh(true);
    }
  });
  const clipboardOperation = createOperationGate(value => { if (!disposed) clipBusy = value; });
  const pairingOperation = createOperationGate(value => { if (!disposed) pairBusy = value; });
  const statuses = setContext(statusContext, createStatusHub());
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
  const canRetryPermission = $derived(linux && !!identity.permission && identity.permission.fingerprint === selected);
  const progressNotice = $derived(workspaceConnectionNotice(displaySnapshot, inputDisplay, canRetryPermission, !!selectedPeer));
  const updateTarget = $derived(snapshot.code === 'ok' && snapshot.activeFingerprint
    ? activePeer ?? identity.permission : undefined);
  const updatePhase = $derived(workspaceUpdatePhase(snapshot));
  const updateNotice = $derived(workspaceUpdateNotice(snapshot));
  const localizedUpdateNotice = $derived(updateNotice ? t(updateNotice).replace('{device}', () => updateTarget?.alias || activePeer?.alias || t('peer')) : '');
  const connectionBadge = $derived(workspaceConnectionBadge(displaySnapshot, inputDisplay, canRetryPermission));
  const savedOverlap = $derived(shownEdge && validOverlap(layout.overlap) ? layout.overlap : null);
  const placementNotice = $derived(overlapNotice(shownEdge, savedOverlap, selectedPeer) || workspacePlacementNotice(shownEdge, selectedPeer));
  const connectionNotice = $derived(snapshot.state !== 'CONNECTED' && placementNotice &&
    (!progressNotice || progressNotice === 'workspace_peer_waiting') ? placementNotice : progressNotice);
  const localPlatform = linux ? 'Ubuntu' : 'Windows';
  const peerName = $derived(activePeer?.alias || selectedPeer?.alias || '—');
  const canPlace = $derived(snapshot.state === 'LOCAL' && hasSavedLayout(layout, layoutPeer, selectedPeer?.fingerprint) && !pairing.job && !busy && !switchBusy);
  const inputActionsReady = $derived(!!bridge && !busy && !inputBusy && !pairBusy && !pairing.job &&
    ['LOCAL', 'CONNECTING', 'CONNECTED', 'RECONNECTING'].includes(snapshot.state) &&
    !['INSTALLING', 'RESTARTING'].includes(updatePhase));
  const canSwitchInput = $derived(inputActionsReady && !switchBusy && !identity.blocked);
  const canPair = $derived(snapshot.state === 'LOCAL' && !switchBusy && !pairing.job && !busy && !pairBusy);
  const canJoin = $derived(canPair && !!candidate && /^\d{6}$/.test(pinInput));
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
    if (busy || !bridge || disposed || (action === 'connect' && (!selectedPeer || placementNotice || identity.blocked))) return;
    if (action !== 'refresh' && action !== 'recheck') returnPlan = undefined;
    const peer = selectedPeer;
    const result = await workspaceOperation(async () => {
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
        return value;
      } catch {
        if (!disposed) workspaceUnavailable();
      } finally {
        if (!disposed && linuxRecovery) linuxRecovering = false;
      }
    }, background);
    // A return may start another switch, so release the manual refresh gate first.
    if (action === 'recheck' && !disposed && result && result.code !== 'busy') observeSwitch(result);
  }
  function workspaceUnavailable() {
    returnPlan = undefined;
    snapshot = {state:'UNKNOWN', peerAlias:'', peers:[], code:'unavailable'};
    error = 'unavailable';
  }
  function applyWorkspaceSnapshot(value, action = 'refresh') {
    // Native lifecycle contention is not a new device observation.
    // Keep the selection and show the refusal without replaying the action.
    if (value.code === 'busy') { error = 'busy'; return; }
    const wasBlocked = identity.blocked;
    snapshot = value;
    if (identity.blocked) {
      returnPlan = undefined;
      error = value.code === 'ok' ? 'stale_peer' : value.code;
      if (!wasBlocked && !busy) void workspacePoll.refresh(true);
      return;
    }
    if (value.state === 'LOCAL') localChoice = selected;
    applyProfileInput(value);
    if (action === 'refresh') observeSwitch(value);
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
      const cadence = auxiliaryCadence({
        idle, hidden:document.hidden, filesOpen:deviceFilesOpen, shelfOpen,
        copying:['SENDING','RECEIVING'].includes(clipboardTransfer?.state),
        replacing:['PREPARING','PENDING','APPLYING'].includes(replacement.value.state),
      });
      lane('connection', connection, async () => {
        await run('refresh', true);
        if (disposed || !layoutController || !selected) return;
        // Selection is populated by the first snapshot. A slow layout read
        // must not delay the next connection snapshot.
        lane('layout', cadence.layout, () => layoutController.status(selected), force || layoutPeer !== selected);
      }, force);
      lane('clipboard', cadence.clipboard, async () => {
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
      lane('replacement', cadence.replacement, pollUIReplacement, force);
      lane('files', cadence.files, () => pollDeviceFiles(force), force);
      lane('offers', cadence.offers, pollOffers, force);
      if (switchingInput) lane('switch', 250, refreshSwitchRequest);
      statuses.tick(force);
      timer = setTimeout(poll, interval);
    }
    let waking = false;
    const wake = () => {
      if (waking || disposed) return;
      waking = true;
      queueMicrotask(() => { waking = false; poll(true); });
    };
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
        recoveryNames = services.recoveryNames(Call, name, linux);
        retryNetwork = (alias, fingerprint) => Call.ByName(name+'RetryNetwork', alias, fingerprint);
        confirmNetwork = (alias, fingerprint) => Call.ByName(name+'ConfirmNetwork', alias, fingerprint);
        if (linux) inboundControl = (fp, allow) => Call.ByName(name + 'SetInboundControl', fp, allow);
        syncTrayLocale = createTrayLocaleSync(value => Call.ByName(name+'SetTrayLocale', value), failed => { if (!disposed) trayLocaleFailed = failed; });
        windowRuntime = Window;
        for (const event of ['common:WindowMaximise','common:WindowUnMaximise','common:WindowFocus','common:WindowLostFocus']) {
          windowEvents.push(Events.On(event, () => {
            void refreshWindowState();
            if (event === 'common:WindowFocus') wake();
          }));
        }
        deviceGroupsBridge = {
          list: () => Call.ByName(name+'DeviceGroups'),
          save: (peer, group) => Call.ByName(name+'SetDeviceGroup', peer, group),
        };
        previewBridge = {
          monitors: services.monitorBridge(Call,name),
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
        monitorBridge = previewBridge.monitors;
        shelfBridge = services.shelfBridge(Call, name, fileBridge);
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
        bridge = services.bridge(Call, name);
        readLimit = fp => Call.ByName(name+'ClipboardLimit',fp);
        saveLimit = (fp,value) => Call.ByName(name+'SaveClipboardLimit',fp,value);
        readScope = fp => Call.ByName(name+'ClipboardChoice',fp);
        clipboardBridge = services.clipboardBridge(Call, name);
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
        readiness = fp => Call.ByName(name+'WorkspaceReadiness',fp);
        migrationCheck = () => Call.ByName(name+'MigrationCheck');
        diagnosticsBridge = services.diagnosticsBridge(Call, name);
        updateSettingsBridge = services.updateSettingsBridge(Call, name);
        appOpenBridge=createAppOpenBridge({PeerAppOpen:(peer,id)=>Call.ByName(name+'PeerAppOpen',peer,id)});
        if (!linux) uiReplacementBridge=createUIReplacementBridge({UIReplacementStatus:()=>Call.ByName(name+'UIReplacementStatus'),RetryUIReplacement:()=>Call.ByName(name+'RetryUIReplacement')});
        shortcutMode = async enabled => {
          try {
            if (await Call.ByName(name+'SetShortcutOnly',enabled)) {
              shortcuts = {...shortcuts,only:enabled};
              return true;
            }
          } catch {}
          return false;
        };
        shortcutSave = async keys => {
          try {
            const result = await Call.ByName(name+'SetInputShortcuts',keys);
            if (['ok','portal'].includes(result.code)) { shortcuts = result; return true; }
          } catch { /* keep previous bindings */ }
          shortcuts = {...shortcuts,code:'unavailable'};
          return false;
        };
        windowEvents.push(Events.On('krasis:update-changed', () => {
          if (!disposed) statuses.invalidate(linux ? 'package' : 'release');
        }));
        windowEvents.push(Events.On('krasis:workspace-changed', () => {
          if (!disposed) void workspacePoll.refresh(true);
        }));
        windowEvents.push(Events.On('krasis:input-shortcut', event => activateShortcut(event.data)));
        shortcutLoad = async () => {
          shortcuts = {keys:{},code:''};
          const result = await Call.ByName(name+'InputShortcuts').catch(() => null);
          if (disposed) return;
          // A registration conflict still returns the saved bindings for editing.
          shortcuts = result?.code && result.keys != null ? result : {keys:{},code:'load_failed'};
        };
        void shortcutLoad();
        await startPolling();
      } catch { if (!disposed) error = 'unavailable'; }
    })();
    return () => { disposed = true; statuses.dispose(); window.removeEventListener('focus', wake); window.removeEventListener('online', wake); document.removeEventListener('visibilitychange',visible); window.removeEventListener('pageshow',wake); clearTimeout(noticeTimer); clearTimeout(timer); windowEvents.forEach(off => off()); };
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
  <ConnectionToolbar {displayPeers} {t} {locale} {linux} {snapshot} {busy} {switchBusy} {selected} {selectedPeer} {appOpenBridge}
    onSelection={id => { localChoice = id; pendingInputDefault = false; }} addDevice={() => openDialog(pairingDlg)} {connectionBadge} available={!!bridge}
    {run} pairingBusy={!!pairing.job} {placementNotice} {canRetryPermission} {canDisconnect} />
  {#snippet networkNotice()}
  {#if activePeer && ['RECONNECTING','CONNECTED'].includes(snapshot.state)}
    {#key activePeer.fingerprint}
      <RecoveryProgress {t} capturePhase={snapshot.capturePhase} state={snapshot.state} peer={activePeer} read={readiness} retry={retryNetwork}
        busy={busy || switchBusy} linkDown={snapshot.linkDown} diagnose={() => openDialog(diagnosticsDlg)} />
    {/key}
  {/if}
  {#if snapshot.listenerStage === "address_listener_bind_failed" && activePeer && confirmNetwork}
    {#key activePeer.fingerprint}<NetworkRecovery peer={activePeer} {t} confirm={confirmNetwork} {busy} />{/key}
  {/if}
  {/snippet}
  <RecoveryBanner {networkNotice} {shortcutNotice} layoutError={selectedPeer && layoutPeer === selected && !['ok','unconfigured'].includes(layout.code) ? layout.code : ''} {t} {locale} {linux} {linuxRecovering} {linuxRecoveryError} {error} {snapshot}
    diagnose={() => openDialog(diagnosticsDlg)} settings={() => openDialog(settingsDlg)} {maintenanceNotice}
    uiReplacement={replacement.value} uiReplacementBusy={replacement.busy} {retryUIReplacement} {setupNotice} {busy} available={!!bridge} {refreshInput}
    {appSettingsCode} {releaseState} {updatePhase} {releasePreferences} {readyReleaseGeneration} />
  <DeviceCanvas {t} {snapshot} {connectionNotice} {placementNotice} openPlacement={() => openDialog(settingsDlg)} {updateNotice} {openUpdates} {inputDisplay} {canRetryPermission} {switchNotice} {switchTarget}
    {peerName} {localPlatform} {savedOverlap} {shownEdge} addDevice={() => openDialog(pairingDlg)} />
  {#if displayPeers.length > 1}
    <DeviceCards peers={displayPeers} {selected} {back} bindings={shortcuts.keys} {locale} {t}
      switchAllowed={canSwitchInput} filesReady={!!fileBridge} shelfReady={!!shelfBridge} act={cardAction} />
  {/if}
  <ClipboardStatus {t} {clipboardEnabled} {clipboardKnown} {clipboardAlias} {clipboard} {clipBusy} {selectedPeer} {toggleClipboard}
    {canRetryClipboard} {retryClipboardPermission} {clipboardTransfer} {clipboardTransferLabel} {clipNotice} bind:clipError />
  <WorkspaceActions {t} {incomingFileCount} devicesReady={!!deviceGroupsBridge}
    filesReady={!!fileBridge} offerCount={shelfOffers.length} shelfReady={!!shelfBridge} {openDeviceDirectory} {openDeviceFiles} {openShelf} {openUpdates}
    updatePending={readyReleaseGeneration > 0 || ['AVAILABLE','READY'].includes(releaseState) || ['WAITING_SAFE_APPLY','WAITING_SAFE_RESTART'].includes(updatePhase)}
    diagnose={() => openDialog(diagnosticsDlg)} settings={() => openDialog(settingsDlg)} about={() => openDialog(aboutDlg)} />
</main>
<dialog bind:this={aboutDlg} aria-labelledby="about-title" onclose={restoreDialogFocus}>
  <div class="dlg-head"><h2 id="about-title">{t('about_app')}</h2></div>
  <div class="dlg-body about-body">
    <div><strong>Krasis <span>{windowVersion}</span></strong>{localPlatform}</div>
    <p>{t('about_description')}</p>
  </div>
  <div class="dlg-foot"><button class="primary" onclick={() => aboutDlg.close()}>{t('close')}</button></div>
</dialog>
<dialog class="wide-dialog workspace-settings" bind:this={settingsDlg} aria-labelledby="workspace-settings-title" onclose={() => { if (!settingsDlg?.open) { settingsOpen = false; restoreDialogFocus(); } }}>
  <WindowTitlebar {locale} version={windowVersion} maximised={windowMaximised} focused={windowFocused} ready={!!windowRuntime} action={windowAction} />
  <div class="dlg-head settings-heading"><h2 id="workspace-settings-title" tabindex="-1">{t('settings')}</h2><span>Krasis {windowVersion}</span></div>
  <div class="dlg-body settings-body">
    <section class="settings-section">
      <h3>{t('placement_settings')}</h3>
      {#if snapshot.state !== 'LOCAL'}<p class="locked">{t('placementLocked')}</p>
      {:else if selectedPeer && layoutPeer === selected && layout.code === 'unconfigured'}<p>{t('unconfigured')}</p>{/if}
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
          <MonitorBoundary {layout} peer={snapshot.code === 'ok' ? selectedPeer : undefined} shortcutOnly={shortcuts.only} bridge={monitorBridge} edge={shownEdge} disabled={!canPlace} {t} />
        {/key}
      {/if}
      {#if layoutPeer === selected && shownEdge && (layout.overlapAvailable || savedOverlap)}
        {#key selected + ':' + shownEdge + ':' + JSON.stringify(savedOverlap)}
          <EdgeOverlap {settingsOpen} {monitorBridge} edge={shownEdge} peer={snapshot.code === 'ok' ? selectedPeer : undefined} saved={savedOverlap} disabled={!canPlace}
            available={layout.overlapAvailable === true} {t} save={setOverlap} setEdge={setPlacement} />
        {/key}
        {#if layout.code === 'overlap_unavailable' || layout.code === 'rejected' || layout.code === 'unavailable'}
          <p role="status">{t('overlap_save_failed')}</p>
        {/if}
      {/if}
      {#if placementNotice}<p role="status">{t(placementNotice)}</p>{/if}
    </section>
    <div class="preferences" class:windows={!linux}>
    {#if !linux}<section class="settings-section"><KeyboardPanel peer={selected} {locale} active={settingsOpen} /></section>{/if}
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
    {#if !linux}
      <section class="settings-section">
        <h3>{t('app_settings')}</h3>
        <AppSettings bind:this={windowsSettings} {locale} active={settingsOpen || updatesOpen} onStatus={(code, state, preferences, readyGeneration) => { appSettingsCode = code; releaseState = state; releasePreferences = preferences; readyReleaseGeneration = readyGeneration; }} />
      </section>
    {/if}
    <section class="settings-section"><label class="language-setting">{t('language')}<select bind:value={locale}>{#each Object.entries(languageNames) as [code, label]}<option value={code} lang={code}>{label}</option>{/each}</select></label>{#if trayLocaleFailed}<p role="status">{t('tray_locale_failed')}</p>{/if}</section>
    </div>
  </div>
  <div class="dlg-foot"><button class="primary" onclick={() => settingsDlg.close()}>{t('close')}</button></div>
</dialog>
<dialog class="wide-dialog updates-dialog" bind:this={updatesDlg} aria-labelledby="update-settings-title" onclose={() => { if (!updatesDlg?.open) { updatesOpen = false; restoreDialogFocus(); } }}>
  <WindowTitlebar {locale} version={windowVersion} maximised={windowMaximised} focused={windowFocused} ready={!!windowRuntime} action={windowAction} />
  {#if updatesOpen}<UpdateSettings sessionFingerprint={updateTarget?.fingerprint} connected={snapshot.state === 'CONNECTED'} clipboardAccess={clipboardEnabled ? clipboard.access : "OFF"} windowsControls={windowsSettings?.updateControls()} ubuntu={linux} bridge={updateSettingsBridge} peers={snapshot.peers} initialPeer={selected} {inputBusy} {locale} progress={localizedUpdateNotice} />{/if}
  <div class="dlg-foot"><button class="primary" onclick={() => updatesDlg.close()}>{t('close')}</button></div>
</dialog>
<dialog class="wide-dialog diagnostics" bind:this={diagnosticsDlg} aria-labelledby="diagnostics-title" onclose={() => { diagnosticsOpen = false; migrationRun++; migrationBusy = false; migrationResult = undefined; restoreDialogFocus(); }}>
  <WindowTitlebar {locale} version={windowVersion} maximised={windowMaximised} focused={windowFocused} ready={!!windowRuntime} action={windowAction} />
  <div class="dlg-head">
    <div class="settings-heading">
      <h2 id="diagnostics-title">{t('diag_title')}</h2>
    <div class="pair-actions diagnostic-actions">
      <button class="primary" disabled={diag.busy || !diagnosticsBridge || ['SAVING','PENDING'].includes(diagnostics.collection?.state)} onclick={() => runDiagnostics('collect')}>{t(['SAVING','PENDING'].includes(diagnostics.collection?.state) ? 'diag_collecting' : 'diag_save')}</button>
      <button disabled={diag.busy || !diagnosticsBridge} onclick={() => runDiagnostics('open')}>{t('diag_open')}</button>
    </div>
    </div>
    <p>{t('diag_help')}</p>
    <p role="status">{#if !diag.acting && diagnostics.collection?.localSaved && !['pending','collected','local_only','partial'].includes(diagnosticNoticeCode(diagnostics))}{t('diag_local_saved')} {/if}{diag.acting ? t('diag_busy') : diag.notice ? t(diag.notice) : diagnostics.code !== 'ok' ? t('diag_' + diagnostics.code) : ''}</p>
    {#if diag.folderFailed}<p role="alert">{t('diag_open_failed')}</p>{/if}
  </div>
  <div class="dlg-body">
    {#if diagnosticsOpen}
      <DiagnosticOverview visible={diagnosticsOpen} {readiness} peer={activePeer ?? selectedPeer} {clipboard} {profiles} {shortcuts} {windowVersion} {t}
        queue={fileResult.transfers?.queue} networkNotice={snapshot.listenerStage === 'address_listener_bind_failed' ? t('address_listener_bind_failed') : ''} {recoveryNames}>
        {#key activePeer?.fingerprint}
          <InputCheck {t} {recoveryNames} connected={!!activePeer && snapshot.state === 'CONNECTED'} />
        {/key}
      </DiagnosticOverview>
    {/if}
    <button disabled={migrationBusy || !migrationCheck} onclick={checkMigration}>{t('migration_check')}</button>
    <p role="status">{migrationBusy ? t('diag_busy') : migrationResult ? migrationSummary(migrationResult, t) : ''}</p>
  </div>
  <div class="dlg-foot"><button class="primary" onclick={() => diagnosticsDlg.close()}>{t('close')}</button></div>
</dialog>
<dialog class="wide-dialog" bind:this={deviceDirectoryDlg} aria-labelledby="device-directory-title" onclose={() => { if (!deviceDirectoryDlg?.open) { deviceDirectoryOpen = false; restoreDialogFocus(); } }}>
  <WindowTitlebar {locale} version={windowVersion} maximised={windowMaximised} focused={windowFocused} ready={!!windowRuntime} action={windowAction} />
  {#if deviceDirectoryOpen}<DeviceDirectory {recoveryNames} {displayPeers} shortcutModel={{...shortcuts,reload:shortcutLoad,save:shortcutSave,setOnly:shortcutMode}} {clipboard} inspect={updateSettingsBridge?.status} peers={snapshot.peers} groups={deviceGroups} groupsUnavailable={deviceGroupsUnavailable} groupsLoading={deviceGroupsLoading} save={saveDeviceGroup}
    switchTo={switchInput} switchAllowed={canSwitchInput} activePeer={activePeer?.fingerprint}
    switching={switchingInput} {requestReleasing} switchNotice={directorySwitchNotice} {previewBridge}
    profileModel={{ profiles, digest:profileDigest, preview:() => profileBridge.preview(), change: changeProfile, busy: profileBusy, status: profileStatus }}
    previewCanEdit={snapshot.state === 'LOCAL' && canSwitchInput} {t} {locale} />{/if}
  <div class="dlg-foot"><button onclick={() => deviceDirectoryDlg.close()}>{t('close')}</button></div>
</dialog>
<dialog class="wide-dialog" bind:this={deviceFilesDlg} aria-labelledby="device-files-title" onclose={() => { if (!deviceFilesDlg?.open) { deviceFilesOpen = false; quickFilePeer = ''; restoreDialogFocus(); } }}>
  <WindowTitlebar {locale} version={windowVersion} maximised={windowMaximised} focused={windowFocused} ready={!!windowRuntime} action={windowAction} />
  {#if deviceFilesOpen}<DeviceFiles unavailable={files.unavailable} incomingFirst={incomingFileCount > 0 && !quickFilePeer} {locale} {t} {fileBridge} peers={displayPeers} result={{ ...fileResult, code: files.unavailable ? 'unavailable' : fileResult.code }} busy={files.busy} run={runDeviceFile} pickBatchFolder={pickDeviceBatchFolder} defaultPeer={quickFilePeer || profileFilePeer} />{/if}
  <div class="dlg-foot"><button onclick={() => deviceFilesDlg.close()}>{t('close')}</button></div>
</dialog>
<dialog class="wide-dialog shelf-dialog" bind:this={shelfDlg} aria-labelledby="clipboard-shelf-title" onclose={() => { if (!shelfDlg?.open) { shelfOpen = false; quickShelfPeer = ''; restoreDialogFocus(); } }}>
  <WindowTitlebar {locale} version={windowVersion} maximised={windowMaximised} focused={windowFocused} ready={!!windowRuntime} action={windowAction} />
  {#if shelfOpen}<ClipboardShelf initialPeer={quickShelfPeer} textOnly={clipboard?.textOnly || clipboard?.scope==='text'} bridge={shelfBridge} {t} {quickAction} {canSwitchInput} {canDisconnect} peers={displayPeers} offers={shelfOffers} {pollOffers} peer={clipboardEnabled ? clipboard.peer : ''} alias={clipboardAlias} />{/if}
  <div class="dlg-foot"><button onclick={() => shelfDlg.close()}>{t('close')}</button></div>
</dialog>
<dialog class="sharing" bind:this={consent} aria-labelledby="clipboard-consent-title" onclose={restoreDialogFocus}>
  <WindowTitlebar {locale} version={windowVersion} maximised={windowMaximised} focused={windowFocused} ready={!!windowRuntime} action={windowAction} />
  <div class="dlg-head"><h2 id="clipboard-consent-title">{t('clipboard')} · <bdi>{snapshot.peers.find(p => p.fingerprint === consentPeer)?.alias || t('peer')}</bdi></h2></div>
  <div class="dlg-body">
    {#if previousScope}
      <p>{t('last_scope')} · {t(previousScope === 'text' ? 'clipboard_saved_text' : previousScope === 'images' ? 'clipboard_saved_images' : 'clipboard_all_formats')}</p>
    {/if}
    <label class="ceiling">{t('clipboard_ceiling')}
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
    <p class="consent-warning">{linux ? t('clipboard_linux_consent') : t('clipboard_consent')}</p>
    <div class="share-options">
      {#each [['session','clipboard_text_session'],['text','clipboard_saved_text'],['images','clipboard_saved_images'],[true,'clipboard_all_formats']] as choice}
        {#if choice[0] === 'session'}<h3>{t('share_session')}</h3>
        {:else if choice[0] === 'text'}<h3>{t('share_saved')}</h3>{/if}
        <button disabled={savingLimit || !(ceiling === 'all' || ceiling === choice[0] || (['text','images'].includes(ceiling) && ['text','session'].includes(choice[0])))} onclick={()=>{consent.close();void setClipboard(consentPeer,choice[0]);}}>{t(choice[1])}</button>
      {/each}
    </div>
  </div>
  <div class="dlg-foot"><button onclick={()=>consent.close()}>{t('cancel')}</button></div>
</dialog>
<dialog class="pairing" bind:this={pairingDlg} aria-labelledby="pair-title" onclose={restoreDialogFocus}>
  <WindowTitlebar {locale} version={windowVersion} maximised={windowMaximised} focused={windowFocused} ready={!!windowRuntime} action={windowAction} />
  <div class="dlg-head"><h2 id="pair-title">{t('pairingTitle')}</h2><p>{t('pairingHelp')}</p></div>
  <div class="dlg-body">
  {#if canDisconnect}<p role="status">{t('pairingLocked')}</p>{/if}
  {#if pairing.pin}<p class="pin-display" role="status">{pairing.pin}</p>{/if}
  <div class="pair-roles">
    <button disabled={!canPair} onclick={() => runPair('invite')}>
      <span>{t('pair_create_here')}</span><strong>{t('createPIN')}</strong>
    </button>
    <button disabled={!canPair} onclick={() => runPair('search')}>
      <span>{t('pair_enter_here')}</span><strong>{t('findDevice')}</strong>
    </button>
  </div>
  {#if pairing.candidates.length}
    <form onsubmit={event => { event.preventDefault(); if (canJoin) void runPair('join'); }}>
    <label class="peer-select">{t('nearby')}<select bind:value={candidate} disabled={!canPair}>{#each pairing.candidates as item, index (item.id)}<option value={item.id}>{t('nearbyDevice')} {index + 1}</option>{/each}</select></label>
    <label class="peer-select">{t('enterPIN')}<input bind:value={pinInput} maxlength="6" inputmode="numeric" autocomplete="one-time-code" disabled={!canPair} /></label>
    <button disabled={!canJoin} type="submit">{t('joinPIN')}</button>
    </form>
  {/if}
  <p role="status">{t(pairNotice || pairingStatusKey(pairing))}</p>
  </div>
  <div class="dlg-foot">
    {#if pairing.job}<button disabled={pairBusy} onclick={() => runPair('cancel')}>{t('cancelPair')}</button>{/if}
    <button class="primary" onclick={() => pairingDlg.close()}>{t('close')}</button></div>
</dialog>
<style>
  :global(body) { padding-top:48px; }
  .sr-only { position:absolute; width:1px; height:1px; margin:-1px; padding:0; overflow:hidden; clip-path:inset(50%); white-space:nowrap; }
  .workspace {
    height:calc(100dvh - 48px); max-width:1240px; padding:clamp(8px,2.5vh,20px) clamp(12px,2.4vw,28px) 8px;
    display:grid; grid-template-columns:minmax(0,1fr); grid-template-rows:auto auto minmax(110px,1fr) auto auto;
    gap:clamp(4px,1vh,10px);
  }
  .wide-dialog { width:min(940px,calc(100vw - 32px)); max-width:none; }
  dialog[open] { display:flex; flex-direction:column; max-height:min(760px,calc(100dvh - 76px)); margin-block:auto; top:48px; }
  dialog[open] :global(.dlg-head), dialog[open] .dlg-foot { flex:none; }
  dialog[open] :global(.dlg-head p) { color:var(--muted); line-height:1.55; text-wrap:pretty; }
  dialog[open] :global(.dlg-body) { max-height:none; overscroll-behavior:contain; scrollbar-width:thin; scroll-padding:10px; }
  .dlg-foot { padding-block:10px; }
  .dlg-foot button { min-width:74px; }
  .about-body { display:flex; align-items:center; flex-wrap:wrap; gap:24px; padding-block:32px; color:#e1dff6; background:linear-gradient(90deg,#141629de,#101229ad),center/cover url('./assets/workspace-wave.svg'); }
  .about-body div { user-select:text; }
  .about-body p { flex:1 1 180px; margin:0; line-height:1.65; text-wrap:balance; color:#f2edff; }
  .sharing,.pairing { width:min(660px,calc(100vw - 32px)); max-width:none; }
  .pairing [role=status]:first-child:not(.pin-display) { color:#ffd398; }
  .about-body strong { display:block; font-size:30px; letter-spacing:-.04em; color:#f4f3ff; user-select:text; }
  .about-body span { color:#cfb9ff; font-variant-numeric:tabular-nums; }
  .diagnostic-actions { margin:0; }
  .diagnostics .dlg-body { padding-top:0; }
  .diagnostics .settings-heading { flex-wrap:wrap; gap:6px; }
  .diagnostics [role=status]:empty { margin:0; }
  .diagnostics [role=alert] { color:#ffb9bf; }
  @media(max-height:560px) {
    dialog[open] :global(.dlg-head) { padding-block:10px; }
    .dlg-foot { padding-block:7px; }
  }
  .settings-heading { display:flex; align-items:center; justify-content:space-between; gap:16px; }
  .settings-heading span { font-size:12px; color:var(--muted); }
  .settings-body { padding-block:0; }
  .preferences { border-top:1px solid var(--line); }
  #workspace-settings-title:focus { outline:none; }
  @media(min-width:900px) {
    .settings-body { display:grid; grid-template-columns:minmax(0,1.25fr) minmax(0,1fr); column-gap:22px; }
    .preferences.windows { display:contents; }
    .windows > .settings-section:is(:first-child,:last-child) { padding-inline-start:22px; border-inline-start:1px solid var(--line); }
    .preferences { border-top:0; border-inline-start:1px solid var(--line); padding-inline-start:22px; }
  }
  .settings-section { padding:14px 0; }
  .settings-section + .settings-section { border-top:1px solid var(--line); }
  .settings-section h3 { font-size:14px; font-weight:600; margin:0 0 12px; }
  .settings-section p { font-size:12px; margin-top:8px; }
  .placement-settings { display:grid; gap:6px; }
  .placement-settings label { justify-content:space-between; margin:0; }
  .placement-settings select { min-width:150px; }
  .settings-section .locked { color:#ffd398; margin:0 0 12px; font-size:13px; }
  .placement-settings button { padding:8px 12px; font-size:13px; }
  .settings-body label.language-setting { display:flex; margin:0; align-items:center; justify-content:space-between; gap:16px; font-size:14px; }
  .language-setting select { min-width:150px; }
  .peer-select { display:flex; align-items:center; gap:20px; margin:20px 0; flex-wrap:wrap; }
  .peer-select select, .peer-select input { min-width:min(220px,100%); max-width:100%; }
  #clipboard-consent-title { overflow-wrap:anywhere; }
  .ceiling { justify-content:space-between; flex-wrap:wrap; }
  .consent-warning { border-inline-start:3px solid #f8c780; padding-inline-start:12px; line-height:1.65; color:#ffe1b8; }
  .share-options { display:grid; gap:6px; }
  .share-options h3 { color:var(--muted); font-size:13px; margin:8px 0 0; }
  .share-options button { justify-content:flex-start; text-align:start; }
  @media(min-width:640px) {
    .share-options { grid-template-columns:repeat(2,minmax(0,1fr)); column-gap:16px; }
    .share-options h3:nth-of-type(2) { grid-area:1/2; }
    .share-options button:not(:first-of-type) { grid-column:2; }
  }
  .share-options button:first-of-type:not(:hover) { background:#3b3356; color:#e9dcff; }
  .pair-roles { display:grid; grid-template-columns:repeat(auto-fit,minmax(min(100%,220px),1fr)); gap:12px; margin-block:16px; }
  .pair-roles button { display:grid; justify-content:stretch; text-align:start; gap:6px; padding:18px; }
  .pair-roles button:not(:hover), .pair-roles button:disabled { background:#393253; }
  .pair-roles button+button:not(:hover), .pair-roles button+button:disabled { background:#243d51; }
  .pair-roles span { color:#d5d6e9; }
  .pair-roles strong { font-size:18px; }
  .peer-select input { font-size:20px; letter-spacing:.18em; font-variant-numeric:tabular-nums; padding:8px 12px; border-radius:6px; border:1px solid var(--line); background:var(--panel); }
  .pin-display { font: 600 clamp(28px, 6vw, 42px)/1.2 ui-monospace, Consolas, monospace; letter-spacing: 0.3em; text-indent: 0.3em; text-align:center; margin: 12px 0 4px; max-width: 100%; overflow-wrap: anywhere; }
</style>
