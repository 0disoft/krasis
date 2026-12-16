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
    queueRetry: (peer,id) => Call.ByName(name+'DeviceFileRetry',peer,id,locale()),
    queueNext: (_peer, id) => Call.ByName(name+'DeviceFileQueueNext', id),
    queueRemove: (_peer, id) => Call.ByName(name+'DeviceFileQueueRemove', id),
  };
}

export function monitorBridge(Call, name) {
  return {
    map: edge => Call.ByName(name+'MonitorMap', edge),
    load: edge => Call.ByName(name+'MonitorSlot', edge),
    save: (edge, slot, tiles) => Call.ByName(name+'SetReviewedMonitorSlot', edge, slot, tiles),
  };
}
