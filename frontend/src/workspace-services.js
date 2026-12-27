import { createBridge } from './bridge.js';
import { createClipboardBridge } from './clipboard-bridge.js';
import { createDiagnosticsBridge } from './diagnostics-bridge.js';
import { createUpdateSettingsBridge } from './update-settings-bridge.js';

export function profileBridge(Call, name) {
  return {
    list: () => Call.ByName(name+'WorkspaceProfiles'),
    preview: () => Call.ByName(name+'WorkspaceBackup'),
    backup: expected => Call.ByName(name+'BackupWorkspace',expected),
    restore: (expected,reviewed) => Call.ByName(name+'RestoreWorkspace',expected,reviewed),
    select: mode => Call.ByName(name+'SelectWorkspaceProfile', mode),
    save: (mode, space) => Call.ByName(name+'SaveWorkspace',mode,space),
    remove: mode => Call.ByName(name+'DeleteWorkspace',mode),
  };
}

export function fileBridge(Call, name, locale) {
  return {
    status: history => Call.ByName(name + (history ? 'DeviceFilesHistory' : 'DeviceFilesStatus')),
    limits: peer => Call.ByName(name+'DeviceFileLimits',peer),
    preview: (peer,retry) => Call.ByName(name+'DeviceFolderPreview',peer,retry,locale()),
    folderSend: (peer,id) => Call.ByName(name+'DeviceFolderSend',peer,id),
    batchCopy: (peer,id) => Call.ByName(name+'DeviceFileBatchCopy',peer,id),
    sendMany: peers => Call.ByName(name+'DeviceFileSendMany', peers, locale()),
    send: peer => Call.ByName(name+'DeviceFileSend', peer, locale()),
    accept: (peer, id) => Call.ByName(name+'DeviceFileAccept', peer, id, locale()),
    decline: (peer, id) => Call.ByName(name+'DeviceFileDecline', peer, id),
    batchFolder: (peer, id) => Call.ByName(name+'DeviceFileBatchFolder', peer, id, locale()),
    batchAccept: (peer, id) => Call.ByName(name+'DeviceFileBatchAccept', peer, id),
    batchDecline: (peer, id) => Call.ByName(name+'DeviceFileBatchDecline', peer, id),
    cancel: (peer, id) => Call.ByName(name+'DeviceFileCancel', peer, id),
    openFolder: (peer, id) => Call.ByName(name+'DeviceFileOpenFolder', peer, id),
    queuePause: (_peer, id) => Call.ByName(name+'DeviceFileQueuePause', id),
    queueResume: (_peer, id) => Call.ByName(name+'DeviceFileQueueResume', id),
    retrySelected: targets => Call.ByName(name+'DeviceFileRetrySelected',targets,locale()),
    queueRetry: (peer,id) => Call.ByName(name+'DeviceFileRetry',peer,id,locale()),
    queueNext: (_peer, id) => Call.ByName(name+'DeviceFileQueueNext', id),
    queueRemove: (_peer, id) => Call.ByName(name+'DeviceFileQueueRemove', id),
  };
}

export function monitorBridge(Call, name) {
  return {
    screen: edge => Call.ByName(name+'BoundaryScreen', edge),
    map: edge => Call.ByName(name+'MonitorMap', edge),
    load: edge => Call.ByName(name+'MonitorSlot', edge),
    save: (edge, slot, tiles) => Call.ByName(name+'SetReviewedMonitorSlot', edge, slot, tiles),
  };
}

export function recoveryNames(Call, name, linux) {
  return {
    linux,
    inputWait: () => Call.ByName(name+'InputWait'),
    timings: () => Call.ByName(name+'HandoffTimings'),
    stages: () => Call.ByName(name+'HandoffStages'),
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
}

export function shelfBridge(Call, name, fileBridge) {
  let shortcutStatus = Call.ByName(name+'ShelfShortcut').catch(() => 'unavailable');
  return {
    recent: expanded => Call.ByName(name+"RecentClipboard",expanded),
    setRecent: (enabled, images, hours) => Call.ByName(name+"SetRecentClipboard", enabled, images, hours),
    useRecent: (id, action) => Call.ByName(name+"RecentClipboardAction",id,action),
    recentThumbnail: id => Call.ByName(name+"RecentThumbnail",id),
    get shortcutStatus() { return shortcutStatus; },
    shortcut(enabled) {
      const previous = shortcutStatus;
      const result = Call.ByName(name+'SetShelfShortcut',enabled).catch(() => 'unavailable');
      shortcutStatus = result.then(code => code === 'unavailable' ? previous : code);
      return result;
    },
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
}

export function bridge(Call, name) {
  return createBridge({
    Refresh: () => Call.ByName(name + 'Refresh'),
    RefreshNow: () => Call.ByName(name + 'RefreshNow'),
    Connect: (alias, fingerprint) => Call.ByName(name + 'Connect', alias, fingerprint),
    SwitchInput: (alias, fingerprint) => Call.ByName(name + 'SwitchInput', alias, fingerprint),
    Disconnect: () => Call.ByName(name + 'Disconnect'),
    Restart: () => Call.ByName(name + 'Restart'),
    InputRefresh: () => Call.ByName(name + 'InputRefresh'),
  });
}

export function clipboardBridge(Call, name) {
  return createClipboardBridge({
    ClipboardStatus:()=>Call.ByName(name+'ClipboardStatus'),
    ClipboardRestricted:(peer,scope)=>Call.ByName(name+'ClipboardRestricted',peer,scope),
    ClipboardSessionText:peer=>Call.ByName(name+'ClipboardSessionText',peer),
    ClipboardSet:(peer,enable)=>Call.ByName(name+'ClipboardSet',peer,enable),
    ClipboardRetryPermission:peer=>Call.ByName(name+'ClipboardRetryPermission',peer),
  });
}

export function diagnosticsBridge(Call, name) {
  return createDiagnosticsBridge({
    DiagnosticsStatus:()=>Call.ByName(name+'DiagnosticsStatus'),
    DiagnosticsCollect:()=>Call.ByName(name+'DiagnosticsCollect'),
    DiagnosticsExport:peer=>Call.ByName(name+'DiagnosticsExport',peer),
    DiagnosticsOpen:()=>Call.ByName(name+'DiagnosticsOpen'),
  });
}

export function updateSettingsBridge(Call, name) {
  return createUpdateSettingsBridge({
    SendUpdate:peer=>Call.ByName(name+'SendUpdate',peer),
    UpdateTransfer:peer=>Call.ByName(name+'UpdateTransfer',peer),
    UpdateSettings:peer=>Call.ByName(name+'UpdateSettings',peer),
    UpdatePermission:(peer,allow)=>Call.ByName(name+'UpdatePermission',peer,allow),
  });
}
