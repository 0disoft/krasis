<script>
  import {getContext, untrack} from 'svelte';
  import {statusContext} from './status-hub.js';

  let {bridge, t, busy, act, savedRecent} = $props();
  let open = $state(false), status = $state.raw(), failed = $state(false);
  let preview = $state(''), image = $state('');
  const hub = getContext(statusContext);
  const key = 'recent-clipboard';
  $effect(() => {
    const expanded = open;
    return hub.subscribe(key, {
      // subscribe reads the interval synchronously. Replies must not recreate the subscription.
      interval: () => expanded && untrack(() => failed || status?.enabled) ? 1500 : Infinity,
      read: () => bridge.recent(expanded),
      apply: value => {
        status = value;
        failed = false;
        if (!value.items?.some(item => item.id === preview)) preview = image = '';
      },
      failed: () => { failed = true; status = undefined; preview = image = ''; },
    });
  });
  function toggle() {
    if (!open && status) status = {...status,items:[]};
    preview = image = '';
  }
  async function configure(enabled, images, hours) {
    await act(() => bridge.setRecent(enabled,images,hours), '');
    status = undefined;
    preview = image = '';
    hub.invalidate(key);
  }
  async function use(id,action) {
    const code = {copy:'shelf_copied', save:'shelf_saved', delete:'shelf_deleted'}[action];
    const ok = await act(() => bridge.useRecent(id,action),code);
    hub.invalidate(key);
    if (ok && action === 'save') await savedRecent();
  }
  let previewRequest = 0;
  async function show(id) {
    const request = ++previewRequest;
    image = '';
    if (preview === id) { preview = ''; return; }
    preview = id;
    let data;
    try { data = await bridge.recentThumbnail(id); }
    catch { data = ''; }
    // Reopening the same item also supersedes its earlier request.
    if (request !== previewRequest || preview !== id) return;
    if (data) image = data;
    else preview = '';
  }
</script>

<details bind:open ontoggle={toggle}>
  <summary>{t('recent_title')}{#if status?.enabled} · <strong>{t('recent_active')}</strong>{/if}</summary>
  {#if open}
    <p>{t('recent_notice')}</p>
    {#if failed}<p role="alert">{t('shelf_error_unavailable')}</p>{/if}
    {#if status}
      <label><input type="checkbox" checked={status.enabled} disabled={busy}
        onchange={e => configure(e.currentTarget.checked,false,0)} /> {t('recent_enable')}</label>
      {#if status.enabled}
        <div class="controls">
          <label><input type="checkbox" disabled={busy} checked={status.images}
            onchange={e => configure(true,e.currentTarget.checked,status.hours)} /> {t('recent_images')}</label>
          <select aria-label={t('recent_time')} value={status.hours} disabled={busy}
            onchange={e => configure(true,status.images,Number(e.currentTarget.value))}>
            <option value={0}>{t('recent_session')}</option>
            <option value={1}>1 h</option><option value={24}>24 h</option>
          </select>
          <button disabled={busy || !status.items?.length} onclick={() => configure(true,status.images,status.hours)}>{t('recent_clear')}</button>
        </div>
        <p role="status">{t('recent_hint')} · {status.items?.length ?? 0}/30</p>
        <div class="entries">
          {#each status.items ?? [] as item (item.id)}
            <article>
              {#if item.kind === 'png'}
                <button aria-expanded={preview === item.id} onclick={() => show(item.id)}>{t('shelf_image')}</button>
                {#if preview === item.id && image}<img alt={t('shelf_image')} src={'data:image/png;base64,'+image} />{/if}
              {:else}<bdi>{item.preview}</bdi>{/if}
              <div class="controls">
                <button disabled={busy} onclick={() => use(item.id,'copy')}>{t('shelf_copy')}</button>
                <button disabled={busy} onclick={() => use(item.id,'save')}>{t('shelf_save')}</button>
                <button disabled={busy} onclick={() => use(item.id,'delete')}>{t('shelf_delete')}</button>
              </div>
            </article>
          {/each}
        </div>
      {/if}
    {/if}
  {/if}
</details>
<style>
  details { margin-block: .75rem; }
  summary { cursor:pointer; }
  p { font-size:.9rem; line-height:1.45; }
  .controls { display:flex; flex-wrap:wrap; gap:.5rem; align-items:center; margin-top:.5rem; }
  .entries { max-height:35vh; overflow:auto; }
  article { border-top:1px solid #80808055; padding:.7rem 0; overflow-wrap:anywhere; }
  img { display:block; max-width:100%; max-height:10rem; }
</style>
