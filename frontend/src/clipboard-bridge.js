// Only consent and bounded transfer metadata cross the WebView boundary.
const clipboardAccessStates = new Set([
 'READY', 'WAITING_PERMISSION', 'RECOVERING', 'PERMISSION_EXPIRED', 'PERMISSION_REQUIRED', 'UNAVAILABLE',
]);

export function clipboardAccessLabel(state) {
 return 'clipboard_access_'+(clipboardAccessStates.has(state) ? state : 'UNKNOWN');
}

export function clipboardAccessNeedsApproval(state) {
 return state==='PERMISSION_EXPIRED' || state==='PERMISSION_REQUIRED';
}

export function projectClipboardTransfer(value) {
 if (!value) return null;
 const format=value.format===undefined?'':value.format;
 if (['PEER_RECEIVED','PEER_READY'].includes(value.state) && (!['png','dib'].includes(format)||value.direction!=='SEND')) return null;
 if (!['','png','dib','files'].includes(format) || !['PREPARING','QUEUED','SENDING','SENT','PEER_RECEIVED','PEER_READY','RECEIVING','READY','APPLIED','FAILED'].includes(value.state)) return null;
 if (format==='' && value.state!=='FAILED') return null;
 const bytes=value.bytes??0,total=value.total??0;
 const limit=format==='files'?64*1024*1024:format===''?64*1024:40*1024*1024;
 if (![bytes,total].every(n=>Number.isSafeInteger(n)&&n>=0&&n<=limit) || total>0&&bytes>total) return null;
 const peerFailure = value.code==='peer_apply_failed' && value.direction==='SEND' && ['png','dib'].includes(format);
 const knownFailure = ['size_limit','item_limit','clipboard_changed','prepare_failed','apply_failed','receive_failed','expired','apply_expired'].includes(value.code);
 const code = peerFailure || knownFailure ? value.code : '';
 return {format,state:value.state,code,bytes,total};
}
export function clipboardTransferLabelKey(value) {
 if (value.format==='files') return 'clipboard_files_'+(value.state==='FAILED'&&value.code?value.code:value.state.toLowerCase());
 if (value.state!=='FAILED') return 'clipboard_image_'+value.state.toLowerCase();
 if (value.code==='peer_apply_failed') return 'clipboard_image_peer_failed';
 if (value.code==='size_limit') return value.format===''?'clipboard_text_size_limit':'clipboard_image_size_limit';
 if (['apply_failed','clipboard_changed','expired','apply_expired'].includes(value.code)) return 'clipboard_files_'+value.code;
 return 'clipboard_content_failed';
}
const imageSendStates = ['PREPARING','QUEUED','SENDING','SENT','PEER_READY','PEER_RECEIVED'];
const imageProgressSize = 1024 * 1024;
const imageProgressDelay = 1000;
const imageReceiptDuration = 5000;

function observedImageNotice(transfer, observation) {
 const {elapsedMillis, stateAgeMillis} = observation;
 const terminal = ['SENT','APPLIED','PEER_RECEIVED','PEER_READY'].includes(transfer.state);
 if (terminal && stateAgeMillis>=imageReceiptDuration) return null;
 const elapsed = terminal ? elapsedMillis : elapsedMillis+stateAgeMillis;
 return Math.max(transfer.bytes,transfer.total)>=imageProgressSize || elapsed>=imageProgressDelay ? transfer : null;
}

// Sample the existing state without exposing a payload ID to the UI. Fast copies that finish between polls
// stay quiet. Only the receiver's APPLIED status means ready to paste here.
function createClipboardNotice(now) {
 let previous;
 return (peer, transfer, observation) => {
  if (!peer || !transfer || transfer.format==='' || transfer.format==='files' || transfer.state==='FAILED') {
   previous=undefined;
   return peer ? transfer : null;
  }
  if (observation && [observation.elapsedMillis,observation.stateAgeMillis].every(n=>Number.isSafeInteger(n)&&n>=0)) {
   previous=undefined;
   return observedImageNotice(transfer,observation);
  }
  const time=now();
  const key=peer+':'+transfer.format+':'+(imageSendStates.includes(transfer.state)?'send':'receive');
  const terminal=['SENT','APPLIED','PEER_RECEIVED','PEER_READY'].includes(transfer.state);
  if (terminal) {
   if (previous?.key!==key || !previous.shown) {
    previous=undefined;
    return null;
   }
   previous.finished??=time;
   return time-previous.finished<imageReceiptDuration ? transfer : null;
  }
  if (previous?.key!==key || previous.finished!==undefined) previous={key, started:time, shown:false};
  previous.shown ||= Math.max(transfer.bytes,transfer.total)>=imageProgressSize || time-previous.started>=imageProgressDelay;
  return previous.shown ? transfer : null;
 };
}

export function createClipboardBridge(binding, now=()=>performance.now()) {
 const notice=createClipboardNotice(now);
 async function call(method,...args) {
  try {
   const value=await binding[method](...args);
   if (!value || typeof value.code!=='string' || typeof value.peer!=='string' ||
       (value.peer!=='' && !/^[a-f0-9]{64}$/i.test(value.peer))) throw new Error();
   const transfer=notice(value.code==='ok'?value.peer:'',projectClipboardTransfer(value.transfer),value.observation);
   const result={peer:value.peer,code:value.code,...(transfer?{transfer}:{})};
   if (value.code==='ok' && value.peer) {
    if (['text','images'].includes(value.scope)) result.scope=value.scope;
    if (value.textOnly === true) result.textOnly = true;
    if (clipboardAccessStates.has(value.access)) result.access=value.access;
    if (clipboardAccessStates.has(value.peerAccess)) result.peerAccess=value.peerAccess;
   }
   return result;
  } catch {
   notice('',null);
   return {peer:'',code:'unavailable'};
  }
 }
 return Object.freeze({
  status:()=>call('ClipboardStatus'),
  retry:peer=>/^[a-f0-9]{64}$/i.test(peer) ? call('ClipboardRetryPermission',peer) : Promise.resolve({peer:'',code:'invalid_peer'}),
  restricted:(peer,scope)=>/^[a-f0-9]{64}$/i.test(peer) && ['text','images'].includes(scope)
    ? call('ClipboardRestricted',peer,scope) : Promise.resolve({peer:'',code:'rejected'}),
  sessionText:peer=>/^[a-f0-9]{64}$/i.test(peer) ? call('ClipboardSessionText',peer) : Promise.resolve({peer:'',code:'invalid_peer'}),
  set:(peer,enable)=>{
   if (!/^[a-f0-9]{64}$/i.test(peer) || typeof enable!=='boolean') return Promise.resolve({peer:'',code:'invalid_peer'});
   return call('ClipboardSet',peer,enable);
  },
 });
}
