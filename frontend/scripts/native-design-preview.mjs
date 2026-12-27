// Local visual QA only. This server is not packaged, talks to no agent, and
// substitutes the Wails module with deterministic, in-memory display fixtures.
import { languageNames } from '../src/locales.js';
import { createServer } from 'node:http';
import { readFile } from 'node:fs/promises';
import { resolve, extname, sep } from 'node:path';
const linux = process.argv.includes('--linux');
const root = resolve(linux ? 'dist-linux' : 'dist-native');
const mime = {'.html':'text/html; charset=utf-8','.js':'text/javascript','.css':'text/css','.svg':'image/svg+xml','.png':'image/png','.ico':'image/x-icon'};
const fixture = `
const peer='a'.repeat(64), build='b'.repeat(40);
const params=new URLSearchParams(location.search);
export const Events={On:(name,handler)=>{
 const listener=e=>handler({data:e.detail});
 window.addEventListener(name,listener);
 return ()=>window.removeEventListener(name,listener);
}};
export const Window={IsMaximised:async()=>false,IsFocused:async()=>true};
const linux=${linux};
const second='b'.repeat(64), third='c'.repeat(64);
const edges={[peer]:params.has('vertical')?'BOTTOM':linux?'RIGHT':'LEFT',[second]:'TOP',[third]:'RIGHT'};
let shortcutReads=0;
let pair={}, keys={}, monitors={}, recoveryHost='', backup, previousScope='', ceiling='all', gesture='';
const profileView=(p)=>({code:'ok',digest:(p.active==='ALL'?'a':p.active.length===32?p.active[0]:'b').repeat(64),profiles:structuredClone(p)});
let releaseStatus=params.has('releaseReady') ? {state:'READY',generation:635,readyGeneration:635} : {state:'CURRENT',generation:634};
let packageStatus={state:'IDLE',generation:0};
const files=[{id:'1',folder:'Photos/Room',name:'sample.png',bytes:1048576},{id:'2',folder:'Photos',name:'demo.bin',bytes:1073741824}];
const batch={id:'review',peer,files,bytes:1074790400,state:'WAITING'};
const transfers={queue:{items:[]},batch:params.has('folder')?batch:null};
const waiting=params.get('state')==='permission';
let state=waiting?'CONNECTING':params.get('state')==='LOCAL'?'LOCAL':params.get('state')==='fault'?'FAULTED':'CONNECTED';
let scope='', textOnly=false, confirmed=false;
if(params.has('bindFailure')) state='RECONNECTING';
let clipboardPeer=params.get('clipboard')==='on'?peer:'';
const clipboardAvailable=params.get('clipboard')!=='unknown';
const alias=params.get('long')==='1'?'오른쪽 노트북 · 아주 긴 기기 이름 테스트':'B';
const profiles={schema:2,active:'ALL',spaces:{
 HOME:{name:'',members:{[peer]:'Primary'},targets:{inputPeer:peer,filePeer:peer}},
 STUDY:{name:'',members:{},targets:{inputPeer:'',filePeer:''}}
}};
if(params.has('recommendations')) profiles.spaces.STUDY.members[second]='Desk';
if(params.has('customSpaces')){
 for(const id of ['c','d']) profiles.spaces[id.repeat(32)]={name:'Desk '+id,members:{},targets:{inputPeer:'',filePeer:''}};
}
const snapshot=()=>({schema:'krasis.desktop/v1',...(state==='CONNECTING' && waiting ? {activeFingerprint:peer} : {}),state,peerAlias:['CONNECTED','RECONNECTING'].includes(state)?alias:'',
 ...(params.has('bindFailure')?{listenerStage:'address_listener_bind_failed'}:{}),inputSetup:'READY',inputState:waiting&&linux?'WAITING_PERMISSION':'SEND_RECEIVE',
 peers:params.has("solo")?[]:[{alias,fingerprint:peer,online:true,lastSeenMillis:Date.now(),inputConnected:state==="CONNECTED",deviceFiles:true,imageClipboard:true,verticalLayout:true,platform:linux?'windows':'ubuntu',releaseUpdates:linux?'APP':'APT',inputState:waiting&&!linux?'WAITING_PERMISSION':'SEND_RECEIVE'},
 ...(params.has('three')?[{alias:'Desk',fingerprint:second,platform:'windows',lastSeenMillis:Date.now()-9000,online:false}]:[]),
 ...(params.has('four')?[{alias:'Study',fingerprint:third,platform:'windows',online:true}]:[])],
 updatePhase:params.has('update')?'WAITING_SAFE_APPLY':'',code:state==='FAULTED'?'recovery_exhausted':'ok',notice:''});
const shelf=[{id:'e'.repeat(32),title:'QA sample',kind:'text',preview:'Example'}, {id:'d'.repeat(32),title:'Photo',kind:'png'}];
let offers=params.has('inbox')?[{peer,id:'f'.repeat(32),kind:'text',size:21}]:[];
export const Call={ByName:async(name,...args)=>{
 const method=name.split('.').at(-1);
 switch(method){
 case 'SetTrayLocale':return ${JSON.stringify(Object.keys(languageNames))}.includes(args[0]);
 case 'SetShortcutOnly':return true;
 case 'InputShortcuts':
   if(params.has('shortcutFailure')){
     if(++shortcutReads===1)return {code:'unavailable',keys:null};
     if(shortcutReads===2)throw new Error('bridge disconnected');
     if(shortcutReads===3)return {code:'unavailable',keys:{7:second}};
   }
   return {code:'ok',keys};
 case 'SetInputShortcuts':keys=args[0];return {code:linux?'portal':'ok',keys};
 case 'ThreeDeviceLayout':return {code:'ok',layout:pair,fourAvailable:!linux};
 case 'SetFourDeviceLayout':pair={first:args[0],second:args[1],third:args[2]};return {code:'ok',layout:pair,fourAvailable:!linux};
 case 'SetThreeDeviceLayout':pair={first:args[0],second:args[1]};return {code:'ok',layout:pair,fourAvailable:!linux};
 case 'SwitchInput':state='CONNECTED';return snapshot();
 case 'DeviceGroups':return {code:'ok',groups:{}};
 case 'RecoveryName':return {code:'ok',host:recoveryHost};
 case 'SaveRecoveryName':recoveryHost=args[1];return {code:'ok',host:recoveryHost};
 case 'ShelfShortcut':return 'off';
 case 'SetShelfShortcut':return args[0]?'ok':'off';
 case 'OfferRecoveryName':return true;
 case 'SuggestedName':return 'desk.local';
 case 'HandoffTimings':return {count:32,p50Micros:4100,p95Micros:8900,p99Micros:13300};
 case 'PeerFeatures':return {files:'supported'};
 case 'PointerPercent':return 100;
 case 'SavePointerPercent':return true;
 case 'EdgeGesture':return gesture;
 case 'SaveEdgeGesture':gesture=args[1];return true;
 case 'ClipboardLimit':return ceiling;
 case 'SaveClipboardLimit':ceiling=args[1];return true;
 case 'ClipboardChoice':return previousScope;
 case 'BackupWorkspace':backup=structuredClone(profiles);return profileView(profiles);
 case 'WorkspaceBackup':return backup?profileView(backup):{code:'unavailable'};
 case 'RestoreWorkspace':Object.assign(profiles,structuredClone(backup));return profileView(profiles);
 case 'WorkspaceProfiles':return profileView(profiles);
 case 'SaveWorkspace':profiles.active=args[0]||'c'.repeat(32);profiles.spaces[profiles.active]=args[1];return {code:'ok',profiles:structuredClone(profiles)};
 case 'DeleteWorkspace':delete profiles.spaces[args[0]];profiles.active='ALL';return {code:'ok',profiles:structuredClone(profiles)};
 case 'SelectWorkspaceProfile':profiles.active=args[0];return profileView(profiles);
 case 'DeviceFileLimits':return !params.has('legacy');
 case 'DeviceFolderPreview':return {code:'ok',id:'review',files,bytes:batch.bytes};
 case 'DeviceFolderSend':transfers.queue={peer,id:'queue',items:files.map(f=>({...f,state:'QUEUED'}))};return {code:'ok',transfers};
 case 'DeviceFileBatchFolder':return {code:'ok',path:'Downloads/Krasis Received'};
 case 'DeviceFileBatchAccept':return {code:'folder_exists',transfers};
 case 'DeviceFileBatchCopy':batch.state='ACCEPTED';return {code:'ok',transfers};
 case 'DeviceFilesHistory':if(params.has('inbox'))return {code:'ok',transfers:{history:[{peer,id:'sample',state:'COMPLETED',name:'Test',directory:'Downloads',finishedMillis:42}]}};
 case 'DeviceFilesStatus':if(params.has('folder'))return {code:'ok',transfers};return {code:'ok',transfers:{incoming:params.has('files')?[{state:'WAITING',peer}]:[]}};
 case 'ConfirmNetwork':confirmed=args[0]===alias&&args[1]===peer;return confirmed;
 case 'MonitorMap':return params.has('dual')?[{left:-1920,top:0,width:1920,height:1080,slot:linux?'':'LEFT',auto:!linux},{left:0,top:0,width:2560,height:1440,slot:linux?'RIGHT':'',auto:linux}]:[];
 case 'MonitorSlot':return params.has('dual')?(monitors[args[0]]||''):'disabled';
 case 'SetReviewedMonitorSlot':case 'SetMonitorSlot':if(params.has('saveError'))return false;monitors[args[0]]=args[1];return true;
 case 'WindowVersion':return 634;
 case 'ClipboardShelfTemporary':shelf.find(i=>i.id===args[0]).expires=args[1]?Date.now()+86400000:0;return 'ok';
 case 'ClipboardShelfCheck':return 'ok';
 case 'ClipboardShelfList':return {code:'ok',items:structuredClone(shelf.filter(i=>[i.title,i.preview,i.folder,...(i.tags||[])].join(' ').includes(args[0])))};
 case 'ClipboardShelfThumbnail':return 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/p9sAAAAASUVORK5CYII=';
 case 'ClipboardShelfLabels':Object.assign(shelf.find(i=>i.id===args[0]),args[1],{title:args[1].name});return 'ok';
 case 'ClipboardShelfOffers':return offers;
 case 'ClipboardShelfDecide':offers=[];return 'ok';
 case 'ClipboardShelfOffer':return args[1]===peer?'ok':'rejected';
 case 'ClipboardShelfCopy':return 'ok';
 case 'DeviceFileOpenFolder':return {code:'ok'};
 case 'ClipboardShelfShare':return args[1]===clipboardPeer && args[0]==='e'.repeat(32)?'ok':'rejected';
 case 'AppSettings':return {schema:'krasis.app-settings/v1',code:'ok',startAtLogin:true,autoUpdate:true};
 case 'CheckRelease':return releaseStatus={state:'READY',generation:635,readyGeneration:635};
 case 'ReleaseStatus':return releaseStatus;
 case 'InstallRelease':return releaseStatus=releaseStatus.state==='READY'?{...releaseStatus,state:'APPLYING'}:releaseStatus;
 case 'RefreshNow':
 case 'Refresh':return snapshot();
 case 'Disconnect':state='LOCAL';return snapshot();
 case 'Connect':state='CONNECTED';return snapshot();
 case 'ClipboardRestricted':previousScope=args[1];textOnly=false;scope=args[1];clipboardPeer=args[0];return {peer:clipboardPeer,code:'ok',scope};
 case 'ClipboardSessionText':scope='';textOnly=true;clipboardPeer=args[0];return {peer:clipboardPeer,code:'ok',textOnly};
 case 'ClipboardStatus':return clipboardAvailable?{peer:clipboardPeer,textOnly,scope,code:'ok',access:'READY',peerAccess:'READY',
   ...(params.has('receipt')?{transfer:{format:'png',direction:'SEND',state:params.get('receipt'),bytes:2097152,total:2097152},
   observation:{elapsedMillis:1300,stateAgeMillis:200}}:{})}:{peer:'',code:'unavailable'};
 case 'ClipboardSet':
  if(!clipboardAvailable)return {peer:'',code:'unavailable'};
  if(params.get('clipboard')==='reject')return {peer:'',code:'rejected'};
  textOnly=false;scope='';clipboardPeer=args[1]?args[0]:'';
  return {peer:clipboardPeer,code:'ok',access:'READY',peerAccess:'READY'};
 case 'PairStatus':return {schema:'krasis.pairing/v1',code:'ok',pin:'',job:'',alias:'',candidates:[]};
 case 'LayoutSet':edges[args[0]]=args[1];
 case 'LayoutStatus':return {edge:edges[args[0]],overlapAvailable:params.has('boundary'),rearm:32,verticalAvailable:true,code:'ok',overlap:params.has('three')?{local:{start:15,end:85},remote:{start:20,end:90}}:null};
 case 'DiagnosticsStatus':return {schema:'krasis.diagnostics/v1',code:'ok',saved:true,received:false,transfer:'NONE'};
 case 'UpdateSettings':return {schema:'krasis.update-settings/v1',code:'ok',peer,permission:'ALLOWED',remotePermission:'ALLOWED',peerState:'ONLINE',
   appGeneration:634,localGeneration:634,localBuild:build,peerGeneration:634,peerBuild:build,comparison:'SAME_BUILD',peerUpdateChannel:linux?'':'APT',
   localDesktop:{app:634,installed:634,candidate:635,channel:linux?'APT':'PREVIEW',phase:'WAITING_SAFE_APPLY'},hold:'INPUT',
   peerDesktop:{app:634,installed:634,candidate:634,channel:linux?'PREVIEW':'APT',phase:'CURRENT'}};
 case 'CheckPackageUpdate':return packageStatus={state:'AVAILABLE',generation:635};
 case 'StartPackageUpdate':return packageStatus={state:'INSTALLING',generation:635};
 case 'PackageUpdateStatus':return packageStatus;
 case 'UpdateTransfer':return {schema:'krasis.update-transfer/v1',peer,state:params.get('job')==='SENDING'?'SENDING':'AGENT_CHANGED',id:'d'.repeat(32),bytes:42,total:100,generation:36,build};
 default:throw Error('Visual fixture does not execute this operation');
 }
}};`;
const server = createServer(async(req,res)=>{
 const url=new URL(req.url,'http://127.0.0.1');
 if(req.method!=='GET'){res.writeHead(405).end();return;}
 if(url.pathname==='/__preview_stop'){
  res.writeHead(200,{'Content-Type':'text/plain; charset=utf-8'}).end('Visual QA stopped');server.close();server.closeIdleConnections();return;
 }
 if(url.pathname==='/wails/runtime.js'){
  res.writeHead(200,{'Content-Type':'text/javascript','Cache-Control':'no-store'}).end(fixture);return;
 }
 try{
  const file=resolve(root,'.'+(url.pathname==='/'?'/index.html':decodeURIComponent(url.pathname)));
  if(!file.startsWith(root+sep)){res.writeHead(403).end();return;}
  const content=await readFile(file);
  res.writeHead(200,{'Content-Type':mime[extname(file)]??'application/octet-stream','Cache-Control':'no-store'}).end(content);
 }catch{res.writeHead(404).end();}
});
const port=linux?4182:4181;
server.listen(port,'127.0.0.1',()=>console.log('Native layout fixtures: http://127.0.0.1:'+port+' (no live agent; 10 minute limit)'));
const timer=setTimeout(()=>{server.close();server.closeAllConnections();},600000);
server.on('close',()=>clearTimeout(timer));
