import test from 'node:test';
import assert from 'node:assert/strict';
import {createClipboardBridge,projectClipboardTransfer,clipboardTransferLabelKey,clipboardAccessNeedsApproval} from './clipboard-bridge.js';
import {nativeCatalogs} from './native-i18n.js';

test('clipboard adapter keeps only acknowledged settings, never content',async()=>{
 const peer='a'.repeat(64);let received;
 const b=createClipboardBridge({
  ClipboardStatus:async()=>({peer,code:'ok',text:'private clipboard'}),
  ClipboardSet:async(...args)=>{received=args;return {peer:'',code:'ok'}},
 });
 assert.deepEqual(await b.status(),{peer,code:'ok'});
 assert.deepEqual(await b.set(peer,false),{peer:'',code:'ok'});
 assert.deepEqual(received,[peer,false]);
 assert.equal((await b.set('../secret',true)).code,'invalid_peer');
});

test('transfer metadata cannot expose paths or raw reasons',()=>{
 assert.deepEqual(projectClipboardTransfer({state:'FAILED',format:'files',code:'size_limit',bytes:0,total:0,path:'private',text:'private'}),{format:'files',state:'FAILED',code:'size_limit',bytes:0,total:0});
 assert.equal(projectClipboardTransfer({state:'SENDING',format:'files',bytes:100,total:10}),null);
 assert.equal(projectClipboardTransfer({state:'FAILED',format:'text'}),null);
 assert.equal(projectClipboardTransfer({state:'PRIVATE',format:'files'}),null);
 assert.equal(projectClipboardTransfer({state:'FAILED',format:'files',code:'private path'}).code,'');
});

test('text and image failures reach the UI with format-specific limits and no content',()=>{
 for (const format of ['', 'png', 'dib']) {
  const value=projectClipboardTransfer({format,state:'FAILED',code:'size_limit',text:'private',path:'private',id:'private',error:'private'});
  assert.deepEqual(Object.keys(value).sort(),['bytes','code','format','state','total']);
  assert.equal(clipboardTransferLabelKey(value),format===''?'clipboard_text_size_limit':'clipboard_image_size_limit');
  const limit=format===''?64*1024:40*1024*1024;
  assert.equal(projectClipboardTransfer({format,state:'FAILED',bytes:limit+1}),null);
  assert.equal(projectClipboardTransfer({format,state:'READY'})?.state,format?'READY':undefined);
  for (const code of ['prepare_failed','apply_failed','receive_failed','expired','apply_expired','private path']) {
   const failure=projectClipboardTransfer({format,state:'FAILED',code});
   const key=clipboardTransferLabelKey(failure);
   assert.ok(!key.includes('private'));
   for (const locale of ['ko','en']) assert.ok(nativeCatalogs[locale][key],`${locale} missing ${key}`);
  }
 }
 assert.equal(projectClipboardTransfer({state:'FAILED',code:'apply_failed'}).format,'');
 assert.equal(projectClipboardTransfer({format:null,state:'FAILED'}),null);
});
test('clipboard failures do not expose native exceptions or guess success',async()=>{
 const b=createClipboardBridge({ClipboardStatus:async()=>{throw new Error('private path')}});
 assert.deepEqual(await b.status(),{peer:'',code:'unavailable'});
});

test('clipboard readiness is optional, and only a local blocked state can suggest retry', async()=>{
 const peer='a'.repeat(64);
 let status={peer,code:'ok',access:'READY',peerAccess:'PERMISSION_EXPIRED'};
 const requested=[];
 const bridge=createClipboardBridge({
  ClipboardStatus:async()=>status,
  ClipboardRetryPermission:async target=>{
   requested.push(target);
   return {peer,code:'ok',access:'RECOVERING',peerAccess:'UNAVAILABLE'};
  },
 });
 assert.deepEqual(await bridge.status(),status);
 assert.equal(clipboardAccessNeedsApproval(status.access),false);
 assert.equal(clipboardAccessNeedsApproval(status.peerAccess),true);
 assert.equal(clipboardAccessNeedsApproval('PERMISSION_REQUIRED'),true);
 assert.equal((await bridge.retry(peer)).access,'RECOVERING');
 assert.equal((await bridge.retry('wrong peer')).code,'invalid_peer');
 assert.deepEqual(requested,[peer]);
 status={peer,code:'ok',access:'private error',clipboardReady:true};
 assert.deepEqual(await bridge.status(),{peer,code:'ok'});
 status={peer:'',code:'ok',access:'READY',peerAccess:'READY'};
 assert.deepEqual(await bridge.status(),{peer:'',code:'ok'});
});

test('only observed image progress yields a brief, truthful terminal notice',async()=>{
 const peer='a'.repeat(64), total=8*1024*1024;
 let time=0, current={peer,code:'ok'};
 const b=createClipboardBridge({ClipboardStatus:async()=>current},()=>time);
 async function label(state, bytes=total, size=total, format='png') {
  current.transfer={state,format,bytes,total:size,data:'private',id:'private'};
  const {transfer}=await b.status();
  if (!transfer) return undefined;
  assert.deepEqual(Object.keys(transfer).sort(), ['bytes','code','format','state','total']);
  const key=clipboardTransferLabelKey(transfer);
  for (const locale of ['ko','en']) assert.ok(nativeCatalogs[locale][key], `${locale} missing ${key}`);
  return key;
 }
 assert.equal(await label('APPLIED'),undefined,'do not replay an already-completed copy');
 assert.equal(await label('SENDING',200),'clipboard_image_sending');
 assert.equal(await label('SENT'),'clipboard_image_sent');
 assert.match(nativeCatalogs.en.clipboard_image_sent,/unconfirmed/);
 assert.equal(await label('APPLIED'),undefined,'a send does not imply native receipt');
 assert.equal(await label('RECEIVING',250,512,'dib'),undefined);
 time=1100;
 assert.equal(await label('RECEIVING',400,512,'dib'),'clipboard_image_receiving');
 assert.equal(await label('READY',512,512,'dib'),'clipboard_image_ready');
 assert.equal(await label('APPLIED',512,512,'dib'),'clipboard_image_applied');
 time=6100;
 assert.equal(await label('APPLIED',512,512,'dib'),undefined,'a latched receipt does not linger');
 assert.equal(await label('QUEUED'),'clipboard_image_queued');
 current.peer='b'.repeat(64);
 assert.equal(await label('SENT'),undefined,'a different peer does not inherit the notice');
 assert.equal(await label('READY',512,512,'files'),'clipboard_files_ready');
});

test('desktop timing preserves a fresh receipt even if polling missed progress',async()=>{
 const peer='a'.repeat(64), total=8*1024*1024;
 let status={peer,code:'ok',transfer:{state:'APPLIED',format:'png',bytes:total,total},
  observation:{elapsedMillis:210,stateAgeMillis:130}};
 const bridge=createClipboardBridge({ClipboardStatus:async()=>status});
 const received=await bridge.status();
 assert.equal(clipboardTransferLabelKey(received.transfer),'clipboard_image_applied');
 assert.equal(received.observation,undefined,'only the transfer projection reaches UI state');
 status.observation.stateAgeMillis=5000;
 assert.equal((await bridge.status()).transfer,undefined);
 status.transfer={state:'SENT',format:'png',bytes:512,total:512};
 status.observation={elapsedMillis:1050,stateAgeMillis:100};
 assert.equal(clipboardTransferLabelKey((await bridge.status()).transfer),'clipboard_image_sent');
 status.observation.elapsedMillis=0;
 assert.equal((await bridge.status()).transfer,undefined);
 status.observation.stateAgeMillis=-1;
 assert.equal((await bridge.status()).transfer,undefined);
});

test('only a matching sender projection describes the remote clipboard, without exposing IDs',async()=>{
 const peer='a'.repeat(64);
 const transfer={state:'PEER_RECEIVED',direction:'SEND',format:'png',id:'private',bytes:123,total:123};
 const observation={elapsedMillis:1400,stateAgeMillis:300};
 const bridge=createClipboardBridge({ClipboardStatus:async()=>({code:'ok',peer,transfer,observation})});
 for(const [state,key] of [['PEER_RECEIVED','clipboard_image_peer_received'],['PEER_READY','clipboard_image_peer_ready'],['FAILED','clipboard_image_peer_failed']]){
  transfer.state=state;
  if(state==='FAILED') transfer.code='peer_apply_failed';
  const result=(await bridge.status()).transfer;
  assert.equal(result.id,undefined);
  assert.equal(clipboardTransferLabelKey(result),key);
  for(const lang of ['ko','en']) assert.ok(nativeCatalogs[lang][key]);
 }
 assert.equal(projectClipboardTransfer({...transfer,state:'PEER_READY',direction:'RECEIVE'}),null);
 assert.equal(projectClipboardTransfer({...transfer,state:'PEER_READY',format:'files'}),null);
});

test('temporary text sharing requires explicit acknowledgement for the target', async () => {
  const peer = 'a'.repeat(64);
  let calls = 0;
  const bridge = createClipboardBridge({ClipboardSessionText: async target => {
    calls++;
    return {peer:target,code:'ok',textOnly:true,text:'private'};
  }});
  assert.equal((await bridge.sessionText('invalid')).code, 'invalid_peer');
  assert.deepEqual(await bridge.sessionText(peer), {peer,code:'ok',textOnly:true});
  assert.equal(calls,1);
});
