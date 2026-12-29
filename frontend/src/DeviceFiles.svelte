<script>
  import { untrack } from 'svelte';
  import FileRetryReview from './FileRetryReview.svelte';
  import VerifiedRate from './VerifiedRate.svelte';
  import PeerOptions from './PeerOptions.svelte';

  let { t, locale, fileBridge, peers, result, unavailable, busy, run, pickBatchFolder, defaultPeer, incomingFirst } = $props();
  // Keep the keyboard order stable if a transfer changes while the dialog is open.
  const reviewFirst = untrack(() => incomingFirst);
  let target = $state('');
  let choseTarget = $state(false);
  let folder = $state(null);
  let folderError = $state(null);
  const batch = $derived(peers.some(peer => peer.fingerprint === result.transfers?.batch?.peer) ? result.transfers.batch : null);
  const chosenFolder = $derived(folder?.id === batch?.id && folder?.peer === batch?.peer ? folder?.path : '');
  const currentFolderError = $derived(folderError?.id === batch?.id && folderError?.peer === batch?.peer ? folderError?.code : '');
  const supported = $derived(peers.filter(peer => peer.deviceFiles));
  const incomingActive = new Set(['WAITING', 'ACCEPTED', 'RECEIVING']);
  const peerIDs = $derived(new Set(peers.map(peer => peer.fingerprint)));
  const visibleJobs = $derived((result.transfers?.incoming ?? []).filter(job => peerIDs.has(job.peer)));
  const incoming = $derived(visibleJobs.filter(job => incomingActive.has(job.state)));
  const recorded = $derived(result.transfers?.history ?? []);
  const historyKeys = $derived(new Set(recorded.map(item => item.peer + ':' + item.id)));
  const received = $derived([
    ...visibleJobs.filter(job => !incomingActive.has(job.state) && !historyKeys.has(job.peer + ':' + job.id)),
    ...recorded,
  ]);
  const dateFormat = $derived(new Intl.DateTimeFormat(locale, { dateStyle: 'short', timeStyle: 'short' }));
  const outgoing = $derived(result.transfers?.outgoing);
  const outgoingActive = $derived(['WAITING', 'ACCEPTED', 'SENDING'].includes(outgoing?.state));
  const queue = $derived(result.transfers?.queue);
  const canQueue = $derived(queue && !queue.unavailable);
  let multi = $state(false);
  let recipients = $state([]);
  const maxTargets = $derived(canQueue ? queue.maxRecipients ?? 0 : 0);
  const multiple = $derived(multi && maxTargets > 1);
  const ready = $derived(recipients.length >= 2 && recipients.length <= maxTargets &&
    recipients.every(id => supported.some(p => p.fingerprint === id)));
  const grouped = $derived(!!queue?.others?.length);
  const queued = $derived(grouped
    ? [queue, ...queue.others].flatMap(group => group.items.map(item => ({...item, peer:group.peer})))
    : queue?.items ?? []);
  const nextItem = $derived(queued.find(item => item.state === 'QUEUED'));
  const pending = $derived(!!nextItem);
  const queueActive = $derived(canQueue && (pending || queued.some(item => item.state === 'ACTIVE')));
  $effect(() => {
    if (!choseTarget && !busy && !outgoingActive && !queueActive && supported.some(peer => peer.fingerprint === defaultPeer)) {
      target = defaultPeer;
    }
  });
  const labels = new Set(['WAITING', 'ACCEPTED', 'SENDING', 'RECEIVING', 'COMPLETED', 'DECLINED', 'FAILED', 'EXPIRED', 'CANCELED', 'QUEUED', 'ACTIVE']);
  const queueErrors = new Set(['disk_space','invalid_file', 'file_too_large', 'source_changed', 'resume_unavailable', 'unavailable', 'interrupted']);
  const linkLabels = new Set(['WAITING_LINK', 'RESUMING']);
  const knownErrors = new Set(['disk_space','folder_exists','large_required','source_changed','busy', 'unavailable', 'peer_unavailable', 'invalid_file', 'file_too_large', 'unsafe_folder', 'stale_offer', 'resume_unavailable', 'queue_full', 'queue_unavailable', 'folder_unavailable', 'folder_open_failed']);

  let large = $state(false);
  let reviewing = $state(false);
  let preview = $state.raw(null);
  let previewError = $state('');
  const reachable = $derived(supported.some(p=>p.fingerprint===target));
  const retryable = $derived(queued.some(item=>item.folder && ['FAILED','EXPIRED'].includes(item.state)));
  const fileName = item => item.folder ? item.folder+'/'+item.name : item.name;
  $effect(() => {
    const peer = target;
    large = false;
    preview = null;
    previewError = '';
    if (!peer || !reachable || !canQueue) return;
    let active = true;
    fileBridge.limits(peer).then(value => { if (active) large = value === true; }).catch(()=>{});
    return () => {active=false;};
  });

  async function review(retry = '') {
    const peer = target;
    if (reviewing || !large || !peer || busy || queueActive || outgoingActive) return;
    reviewing = true;
    previewError = '';
    try {
      const v = await fileBridge.preview(peer,retry);
      if (peer !== target) return;
      if (v?.code==='ok') preview = {...v,peer};
      else if (v?.code!=='cancelled') previewError=knownErrors.has(v?.code)?v.code:'unavailable';
    } catch {previewError='unavailable';}
    finally {reviewing=false;}
  }

  async function chooseFolder(offer) {
    const selection = await pickBatchFolder(offer.peer, offer.id);
    if (selection?.code === 'ok') {
      folderError = null;
      folder = {id:offer.id, peer:offer.peer, path:selection.path};
    } else if (selection?.code !== 'cancelled') {
      folderError = {id:offer.id, peer:offer.peer, code:selection?.code ?? 'unavailable'};
    }
  }

  async function decideBatch(action, offer) {
    folderError = null;
    const code = await run(action, offer.peer, offer.id);
    if (code==='folder_exists') folderError={id:offer.id,peer:offer.peer,code};
    else folder=null;
  }

  function alias(fp) {
    return peers.find(peer => peer.fingerprint === fp)?.alias ?? t('device_previous_sender');
  }

  function size(bytes) {
    const n = new Intl.NumberFormat(locale, { maximumFractionDigits: 1 });
    if (bytes < 1024) return n.format(bytes) + ' B';
    if (bytes < 1024 ** 2) return n.format(bytes / 1024) + ' KiB';
    if (bytes >= 1024 ** 3) return n.format(bytes / (1024 ** 3)) + ' GiB';
    return n.format(bytes / (1024 ** 2)) + ' MiB';
  }
</script>

{#snippet transferState(job)}
  <span role="status">{t('device_file_' + (linkLabels.has(job.link) ? job.link : labels.has(job.state) ? job.state : 'FAILED'))}</span>
{/snippet}

{#snippet verified(job)}
  {#if Number.isSafeInteger(job.verified) && job.verified >= 0 && job.bytes > 0}
    <progress max={job.bytes} value={job.verified} aria-label={t('device_file_verified_label')}></progress>
    <span>{t('device_file_verified_amount').replace('{received}', () => size(job.verified)).replace('{total}', () => size(job.bytes))}</span>
    <VerifiedRate {job} {size} {locale} {t} />
  {/if}
{/snippet}

<div class="dlg-head"><h2 id="device-files-title">{t('device_files')}</h2></div>
<div class="dlg-body device-file-body">
  {#if reviewFirst}{@render incomingSection()}{/if}
  <section aria-labelledby="device-file-send-title">
    <h3 id="device-file-send-title">{t('device_file_send_title')}</h3>
    {#if supported.length}
      {#if maxTargets > 1 && (supported.length > 1 || multi)}
        <label><input type="checkbox" checked={multiple} disabled={!!busy || reviewing || !!preview || outgoingActive || queueActive}
          onchange={e => { multi = e.currentTarget.checked; recipients = multi && reachable ? [target] : []; }} />
          {t('files_multi')}</label>
      {/if}
      {#if multiple}
        <fieldset disabled={!!busy || outgoingActive || queueActive}>
          <legend>{t('device_file_destination')} · {recipients.length}/{maxTargets}</legend>
          {#each supported as device (device.fingerprint)}
            <label><input type="checkbox" value={device.fingerprint} bind:group={recipients}
              disabled={recipients.length >= maxTargets && !recipients.includes(device.fingerprint)} />
              <bdi>{device.alias}</bdi> · {device.fingerprint.slice(0,8)}</label>
          {/each}
          <p class="hint">{t('files_multi_hint')}</p>
          {#if recipients.some(id => !supported.some(p => p.fingerprint === id))}
            <button onclick={() => recipients = recipients.filter(id => supported.some(p => p.fingerprint === id))}>{t('device_file_queue_remove')} · {t('device_file_error_peer_unavailable')}</button>
          {/if}
          <button class="primary" disabled={!ready} onclick={() => run('sendMany',[...recipients])}>
            {t('files_multi_send').replace('{count}',String(recipients.length))}
          </button>
        </fieldset>
      {:else}
      <div class="file-controls">
        <label>{t('device_file_destination')}
          <select bind:value={target} onchange={() => { choseTarget = true; }} disabled={!!busy || reviewing || outgoingActive || queueActive}>
            <option value="">{t('choose')}</option>
            <PeerOptions peers={supported} />
          </select>
        </label>
        <button class="primary" disabled={!!busy || reviewing || !!preview || outgoingActive || queueActive || !supported.some(peer => peer.fingerprint === target)} onclick={() => run('send', target)}>
          {t(canQueue ? 'device_file_choose_many' : 'device_file_choose')}
        </button>
        {#if large}
          <button disabled={!!busy || reviewing || !!preview || queueActive || outgoingActive} onclick={()=>review()}>{t('folder_pick')}</button>
        {/if}
      </div>
      {#if preview && preview.peer===target && large}
        <div class="file-batch">
          <strong>{t('folder_review')} · <bdi>{alias(target)}</bdi></strong>
          <p>{t('device_batch_total').replace('{count}',()=>preview.files.length).replace('{size}',()=>size(preview.bytes ?? 0))}</p>
          <ul class="batch-list">
            {#each preview.files as file}<li><bdi>{fileName(file)}</bdi> <span>{size(file.bytes)}</span></li>{/each}
          </ul>
          <div class="file-controls">
            <button class="primary" disabled={!!busy || queueActive || outgoingActive} onclick={()=>{void run('folderSend',target,preview.id);preview=null;}}>{t('folder_send')}</button>
            <button onclick={()=>preview=null}>{t('cancel')}</button>
          </div>
        </div>
      {/if}
      {#if previewError}<p class="file-error" role="status">{t('device_file_error_'+previewError)}</p>{/if}
      <p class="hint">{t(large ? 'folder_limits' : canQueue ? 'device_file_queue_limit' : 'device_file_limit')}</p>
      {/if}
    {:else}
      <p>{t(peers.length ? 'device_file_no_peer' : 'device_file_pair')}</p>
    {/if}
    {#if queue?.unavailable && result.code !== 'queue_unavailable'}<p class="file-error" role="status">{t('device_file_error_queue_unavailable')}</p>{/if}
    {#if queued.length}
      <div class="file-controls queue-controls">
        <strong>{t('device_file_queue')}{#if !grouped} · <bdi>{alias(queue.peer)}</bdi>{/if}</strong>
        {#if retryable && !multiple && !queueActive && large && target===queue.peer}
          <button disabled={!!busy || reviewing || !!preview || outgoingActive} onclick={()=>review(queue.id)}>{t('folder_retry')}</button>
        {/if}
        {#if pending}
          <button disabled={!!busy || queue.unavailable} onclick={() => run(queue.paused ? 'queueResume' : 'queuePause', queue.peer, queue.id)}>
            {t(queue.paused ? 'device_file_queue_resume' : 'device_file_queue_pause')}
          </button>
        {/if}
      </div>
      {#if grouped}
        <FileRetryReview {queue} {peers} {run} {size} {t}
          disabled={!!busy || reviewing || !!preview || queueActive || outgoingActive || !canQueue || unavailable} />
      {/if}
      {#if pending && queue.paused}<p class="hint" role="status">{t('device_file_queue_paused')}</p>{/if}
      <ul>
        {#each queued as item (item.id)}
          {@const current = item.state === 'ACTIVE' && outgoing?.id === item.id ? outgoing : null}
          <li class="file-job">
            <div class="file-detail">
              {#if grouped}<span><bdi>{alias(item.peer)}</bdi> · {item.peer.slice(0,8)}</span>{/if}
              <strong><bdi>{fileName(item)}</bdi></strong>
              {#if !item.code || item.bytes > 0}<span>{size(item.bytes)}</span>{/if}
              {@render transferState(current ?? item)}
              {#if current}{@render verified(current)}{/if}
              {#if queueErrors.has(item.code)}<span>{t('device_file_error_' + item.code)}</span>{/if}
            </div>
            {#if item.state === 'QUEUED'}
              {#if (!grouped || item.peer === queue.peer) && item.id !== nextItem?.id}
                <button disabled={!!busy || queue.unavailable} onclick={() => run('queueNext', queue.peer, item.id)}>{t('queue_first')}</button>
              {/if}
              <button disabled={!!busy || queue.unavailable} onclick={() => run('queueRemove', queue.peer, item.id)}>{t('device_file_queue_remove')}</button>
            {:else if !item.folder && ['FAILED','EXPIRED'].includes(item.state) && !queueActive && (grouped ? supported.some(p => p.fingerprint === item.peer) : queue.peer === target) && !queue.unavailable}
              <button disabled={!!busy || reviewing || !!preview || outgoingActive} onclick={() => run('queueRetry', item.peer ?? queue.peer, item.id)}>{t('file_reselect')}</button>
            {:else if current && (current.state === 'WAITING' || current.verified !== undefined)}
              <button disabled={!!busy} onclick={() => run('cancel', current.peer, current.id)}>{t('cancel')}</button>
            {/if}
          </li>
        {/each}
      </ul>
    {/if}
    {#if outgoing && !queued.some(item => item.id === outgoing.id)}
      <div class="file-job">
        <div class="file-detail">
          <strong><bdi>{outgoing.name}</bdi></strong>
          <span><bdi>{alias(outgoing.peer)}</bdi> · {size(outgoing.bytes)}</span>
          {@render transferState(outgoing)}
          {#if outgoingActive}{@render verified(outgoing)}{/if}
        </div>
        {#if outgoing.state === 'WAITING' || (outgoingActive && outgoing.verified !== undefined)}
          <button disabled={!!busy} onclick={() => run('cancel', outgoing.peer, outgoing.id)}>{t('cancel')}</button>
        {/if}
      </div>
    {/if}
  </section>
  {#snippet incomingSection()}
  <section class:empty={!incoming.length && !batch} aria-labelledby="device-file-incoming-title">
    <h3 id="device-file-incoming-title" data-waiting-request={reviewFirst || undefined} tabindex="-1">{t('device_file_incoming')}</h3>
    {#if batch}
      <div class="file-batch" class:waiting={batch.state === 'WAITING'}>
        <div class="file-detail">
          <strong>{t('device_batch_title')} · <bdi>{alias(batch.peer)}</bdi></strong>
          <span>{t('device_batch_total').replace('{count}', () => batch.files.length).replace('{size}', () => size(batch.bytes))}</span>
          <ul class="batch-list">
            {#each batch.files as file (file.id)}
              <li><bdi>{fileName(file)}</bdi> <span>{size(file.bytes)}</span></li>
            {/each}
          </ul>
          {#if chosenFolder || batch.directory}
            <span class="file-directory">{t('device_batch_folder')} <bdi>{batch.directory || chosenFolder}</bdi></span>
          {/if}
          {#if batch.state === 'ACCEPTED'}
            <span role="status">{t('device_batch_accepted')}</span>
          {/if}
        </div>
        {#if batch.state === 'WAITING'}
          {#if knownErrors.has(currentFolderError)}<p class="file-error" role="status">{t('device_file_error_' + currentFolderError)}</p>{/if}
          <div class="file-controls">
            <button class:primary={!chosenFolder} disabled={!!busy} onclick={() => chooseFolder(batch)}>{t('device_batch_choose_folder')}</button>
            {#if chosenFolder && currentFolderError==='folder_exists' && batch.files[0]?.folder}
              <button class="primary" disabled={!!busy} onclick={()=>decideBatch('batchCopy',batch)}>{t('folder_copy')}</button>
            {:else if chosenFolder}<button class="primary" disabled={!!busy} onclick={() => decideBatch('batchAccept', batch)}>{t('device_batch_accept')}</button>{/if}
            <button disabled={!!busy} onclick={() => decideBatch('batchDecline', batch)}>{t('device_file_decline')}</button>
          </div>
        {/if}
      </div>
    {/if}
    {#if !incoming.length && !batch}<p>{t('device_file_empty')}</p>{/if}
    <ul>
      {#each incoming as job (job.id + job.peer)}
        <li class="file-job" class:waiting={job.state === 'WAITING'}>
          <div class="file-detail">
            <strong><bdi>{job.name}</bdi></strong>
            <span><bdi>{alias(job.peer)}</bdi> · {size(job.bytes)}</span>
            {#if job.state !== 'WAITING'}
              {@render transferState(job)}
              {@render verified(job)}
            {/if}
          </div>
          {#if job.state === 'WAITING'}
            <div class="file-controls">
              <button class="primary" disabled={!!busy} onclick={() => run('accept', job.peer, job.id)}>{t('device_file_accept')}</button>
              <button disabled={!!busy} onclick={() => run('decline', job.peer, job.id)}>{t('device_file_decline')}</button>
            </div>
          {/if}
        </li>
      {/each}
    </ul>
  </section>
  {/snippet}
  {#if !reviewFirst}{@render incomingSection()}{/if}
  <section class:empty={!received.length && !result.transfers?.historyUnavailable} aria-labelledby="received-file-title">
    <h3 id="received-file-title">{t('device_file_history')}</h3>
    {#if result.transfers?.historyUnavailable}
      <p class="file-error" role="status">{t('device_file_history_unavailable')}</p>
    {/if}
    {#if !received.length && !result.transfers?.historyUnavailable && result.code !== 'unavailable'}
      <p>{t('device_file_history_empty')}</p>
    {/if}
    <ul>
      {#each received as job (job.id + job.peer)}
        <li class="file-job">
          <div class="file-detail">
            <strong><bdi>{job.name}</bdi></strong>
            <span><bdi>{alias(job.peer)}</bdi> · {size(job.bytes)}{#if job.finishedMillis} · {dateFormat.format(job.finishedMillis)}{/if}</span>
            <span>{t('device_file_' + (labels.has(job.state) ? job.state : 'FAILED'))}</span>
            {#if job.state === 'COMPLETED' && job.directory}
              <span class="file-directory"><bdi>{job.directory}</bdi></span>
            {/if}
          </div>
          {#if job.state === 'COMPLETED' && job.directory && job.finishedMillis > 0 && recorded.includes(job)}
            <button disabled={!!busy} onclick={() => run('openFolder', job.peer, job.id)}>{t('device_file_open_folder')}</button>
          {/if}
        </li>
      {/each}
    </ul>
  </section>
  {#if result.code!=='folder_exists' && knownErrors.has(result.code)}<p class="file-error" role="status">{t('device_file_error_' + result.code)}</p>{/if}
</div>

<style>
  @media(min-width:880px) {
    .device-file-body { display:grid; grid-template-columns:repeat(2,minmax(0,1fr)); gap:20px; align-items:start; }
    .device-file-body section:nth-of-type(2) { border:0; padding:0; margin:0; }
    .device-file-body section:first-of-type { border-inline-end:1px solid var(--line); padding-inline-end:20px; }
    .device-file-body section:last-of-type,.device-file-body > p { grid-column:1/-1; margin:0; }
  }
  #device-file-incoming-title:focus { outline:none; color:#ffd094; }
  fieldset { display:grid; gap:.55rem; margin:.6rem 0; padding:0; border:0; min-width:0; }
  fieldset label { overflow-wrap:anywhere; }
  section + section { margin-top: 16px; padding-top: 12px; border-top: 1px solid #454a55; }
  h3 { font-size: 15px; margin: 0 0 8px; }
  p { margin: 6px 0; }
  .file-controls { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
  .queue-controls { margin: 8px 0; justify-content: space-between; }
  .file-controls label { margin:3px 0; max-width:100%; flex:1 1 224px; }
  .file-controls label select { flex:1; min-width:0; text-overflow:ellipsis; }
  .empty { display:flex; align-items:baseline; flex-wrap:wrap; gap:4px 16px; }
  .empty h3 { flex:0 0 9em; }
  .empty p { flex:1 1 14em; }
  .empty h3, .empty p { margin:0; font-size:14px; }
  .empty p { color:var(--muted); }
  select { max-width:100%; }
  .hint, .file-detail span { color: #b4b8c7; font-size: .88em; }
  ul { list-style: none; padding: 0; margin: 0; }
  .file-job { display: flex; flex-wrap: wrap; justify-content: space-between; align-items: center; padding: 12px 0; gap: 8px; border-top:1px solid var(--line); }
  .file-detail { flex: 1 1 170px; min-width: 0; display: grid; gap: 4px; overflow-wrap: anywhere; }
  progress { width: 100%; height: 8px; accent-color: #a675f2; }
  .file-batch { display: grid; gap: 9px; padding: 4px 0; }
  .waiting { border-inline-start:3px solid #eaba7d; padding-inline-start:14px; }
  .waiting strong { color:#ffe3bf; }
  .batch-list { display:grid; gap:5px; margin:6px 0; max-height:25dvh; overflow:auto; scrollbar-width:thin; }
  .batch-list span { font-variant-numeric:tabular-nums; white-space:nowrap; }
  .batch-list bdi { flex:1; min-width:0; }
  .file-detail .file-directory { color:#d2c0ff; user-select:text; }
  .batch-list li { overflow-wrap:anywhere; font-size:14px; display: flex; flex-wrap: wrap; column-gap: 8px; justify-content: space-between; }

  .file-error { color: #ffc2cb; margin-top: 12px; }
</style>
