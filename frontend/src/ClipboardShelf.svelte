<script>
  import { onMount } from 'svelte';

  let { bridge, t, peer = '', alias = '' } = $props();
  let pendingShare = $state(null);

  $effect(() => {
    if (pendingShare && (pendingShare.peer !== peer || pendingShare.alias !== alias)) pendingShare = null;
  });

  function confirmShare() {
    const target = pendingShare;
    pendingShare = null;
    if (!target || !peer || target.peer !== peer || target.alias !== alias) return;
    return act(() => bridge.share(target.id, target.peer), 'shelf_queued');
  }
  let query = $state('');
  let favoritesOnly = $state(false);
  let favoritesUnavailable = $state(false);
  let title = $state('');
  let text = $state('');
  let png = $state('');
  let filename = $state('');
  let items = $state([]);
  let notice = $state('');
  let listError = $state('');
  let loading = $state(true);
  let busy = $state(false);
  let searchInput = $state.raw();
  let resultList = $state.raw();
  const visibleItems = $derived(favoritesOnly ? items.filter(item => item.favorite) : items);
  let timer;
  let revision = 0;
  let active = true;
  const maxPNG = 8 * 1024 * 1024;

  async function refresh() {
    pendingShare = null;
    const read = ++revision;
    const search = query;
    loading = true;
    listError = '';
    try {
      const result = await bridge.list(search);
      if (!active || read !== revision) return;
      if (result.code !== 'ok') {
        listError = 'shelf_error_unavailable';
        return;
      }
      items = result.items ?? [];
      favoritesUnavailable = result.favoritesUnavailable === true;
      if (favoritesUnavailable) favoritesOnly = false;
    } catch {
      if (active && read === revision) listError = 'shelf_error_unavailable';
    } finally {
      if (active && read === revision) loading = false;
    }
  }

  onMount(() => {
    void refresh();
    return () => { active = false; clearTimeout(timer); };
  });

  function searchChanged() {
    ++revision;
    loading = true;
    clearTimeout(timer);
    timer = setTimeout(refresh, 180);
  }

  async function act(run, success) {
    if (busy) return;
    busy = true;
    notice = '';
    try {
      const code = await run();
      if (!active) return;
      if (code === 'ok') {
        notice = success;
        return true;
      }
      notice = ['invalid', 'full', 'missing', 'update_agent', 'share_update', 'rejected'].includes(code)
        ? 'shelf_error_' + code : 'shelf_error_unavailable';
    } catch {
      if (active) notice = 'shelf_error_unavailable';
    } finally {
      if (active) busy = false;
    }
  }

  async function loadPNG(file) {
    if (busy) return;
    if (!file || file.type !== 'image/png' || file.size === 0 || file.size > maxPNG) {
      notice = 'shelf_error_png';
      return;
    }
    busy = true;
    notice = '';
    try {
      const reader = new FileReader();
      const data = await new Promise((resolve, reject) => {
        reader.onload = () => resolve(reader.result);
        reader.onerror = reject;
        reader.onabort = reject;
        reader.readAsDataURL(file);
      });
      if (active) {
        png = data.slice(data.indexOf(',') + 1);
        filename = file.name;
      }
    } catch {
      if (active) notice = 'shelf_error_png';
    } finally {
      if (active) busy = false;
    }
  }

  function paste(event) {
    const image = [...(event.clipboardData?.items ?? [])].find(item => item.type.startsWith('image/'));
    if (!image || (event.clipboardData.types.includes('text/plain') && image.type !== 'image/png')) return;
    event.preventDefault();
    if (image.type !== 'image/png') {
      notice = 'shelf_error_png';
      return;
    }
    void loadPNG(image.getAsFile());
  }

  async function save(event) {
    event.preventDefault();
    if (!(await act(() => bridge.save({ title, text: png ? '' : text, png: png || null }), 'shelf_saved'))) return;
    title = '';
    text = '';
    png = '';
    filename = '';
    query = '';
    clearTimeout(timer);
    await refresh();
  }

  function copyResult(id) {
    return act(() => bridge.copy(id), 'shelf_copied');
  }

  function resultKeys(event) {
    if (event.isComposing || event.altKey || event.ctrlKey || event.metaKey || event.shiftKey ||
        loading || listError || busy) return;
    if (event.key === 'Enter') {
      event.preventDefault();
      if (event.repeat) return;
      const id = event.currentTarget === searchInput ? visibleItems[0]?.id : event.currentTarget.dataset.shelfCopy;
      if (id) void copyResult(id);
      return;
    }
    if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp') return;
    const buttons = Array.from(resultList?.querySelectorAll('[data-shelf-copy]') ?? []);
    const current = buttons.indexOf(event.currentTarget);
    if (current === -1 && event.key === 'ArrowUp') return;
    const next = buttons[current + (event.key === 'ArrowDown' ? 1 : -1)];
    if (next || current === 0 && event.key === 'ArrowUp') {
      event.preventDefault();
      (next ?? searchInput).focus();
    }
  }

  async function favorite(item) {
    const next = !item.favorite;
    const message = next ? 'shelf_favorite_added' : 'shelf_favorite_removed';
    if (!(await act(() => bridge.setFavorite(item.id, next), message))) return;
    await refresh();
    if (active) searchInput?.focus();
  }

  async function remove(id) {
    if (await act(() => bridge.remove(id), 'shelf_deleted')) await refresh();
  }
</script>

<div class="dlg-head"><h2 id="clipboard-shelf-title">{t('shelf_title')}</h2><p>{t('shelf_help')}</p></div>
<div class="dlg-body shelf-body">
  <section aria-label={t('shelf_saved_items')}>
    <div class="shelf-search-row">
      <label class="shelf-search">{t('shelf_search')}
        <input data-shelf-search type="search" bind:this={searchInput} bind:value={query} oninput={searchChanged} onkeydown={resultKeys} maxlength="128" />
      </label>
      <button type="button" class="shelf-favorites" aria-pressed={favoritesOnly} disabled={favoritesUnavailable} onclick={() => { favoritesOnly = !favoritesOnly; }}>{t('shelf_favorites')}</button>
    </div>
    <p class="shelf-hint">{t('shelf_copy_shortcut')}</p>
    {#if favoritesUnavailable}<p role="status">{t('shelf_favorites_unavailable')}</p>{/if}
    {#if listError}
      <p role="status">{t(listError)}</p>
      <button onclick={refresh}>{t('shelf_retry')}</button>
    {:else if loading}<p role="status">{t('shelf_loading')}</p>
    {:else if visibleItems.length === 0}<p>{t(query.trim() ? 'shelf_no_matches' : favoritesOnly ? 'shelf_no_favorites' : 'shelf_empty')}</p>
    {:else}
      <ul class="shelf-items" bind:this={resultList}>
        {#each visibleItems as item (item.id)}
          {@const name = item.title || (item.kind === 'png' ? t('shelf_image') : item.preview)}
          <li>
            <div class="shelf-item-summary">
              <strong>{name}</strong>
              {#if item.title}<span>{item.kind === 'png' ? t('shelf_image') : item.preview}</span>{/if}
            </div>
            <button type="button" class="shelf-star" aria-pressed={!!item.favorite} title={t('shelf_favorite')} aria-label={t('shelf_favorite') + ' · ' + name} disabled={busy || favoritesUnavailable} onclick={() => favorite(item)}>{item.favorite ? '★' : '☆'}</button>
            <button type="button" data-shelf-copy={item.id} aria-disabled={busy} aria-label={t('shelf_copy') + ' · ' + name} onkeydown={resultKeys} onclick={() => copyResult(item.id)}>{t('shelf_copy')}</button>
            {#if peer && alias}
              <button type="button" disabled={busy} aria-label={t('shelf_share') + ' · ' + name}
                onclick={() => pendingShare = { id:item.id, peer, alias }}>{t('shelf_share')}</button>
            {/if}
            <button type="button" disabled={busy} aria-label={t('shelf_delete') + ' · ' + name} onclick={() => remove(item.id)}>{t('shelf_delete')}</button>
            {#if peer && pendingShare?.id === item.id && pendingShare.peer === peer && pendingShare.alias === alias}
              <div class="confirm-share">
                <span>{t('shelf_confirm_share').replace('{device}', () => alias)}</span>
                <button type="button" disabled={busy} onclick={() => pendingShare = null}>{t('shelf_cancel_share')}</button>
                <button type="button" disabled={busy} class="primary" onclick={confirmShare}>{t('shelf_send_once')}</button>
              </div>
            {/if}
          </li>
        {/each}
      </ul>
    {/if}
  </section>
  <p class="shelf-notice" role="status">{notice ? t(notice) : ''}</p>
  <details class="shelf-add">
    <summary>{t('shelf_add_item')}</summary>
    <form onsubmit={save}>
      <div class="shelf-fields">
        <label>{t('shelf_name')}<input bind:value={title} maxlength="80" disabled={busy} /></label>
        {#if png}
          <div class="shelf-attachment">
            <span>{filename || t('shelf_image')}</span>
            <button type="button" disabled={busy} onclick={() => { png = ''; filename = ''; }}>{t('shelf_remove_image')}</button>
          </div>
        {:else}
          <label>{t('shelf_content')}<textarea bind:value={text} onpaste={paste} rows="3" maxlength="65536" disabled={busy} placeholder={t('shelf_paste')}></textarea></label>
          <label class="shelf-file">{t('shelf_choose_png')}
            <input type="file" accept="image/png" disabled={busy} onchange={event => {
              const input = event.currentTarget;
              if (input.files?.length) void loadPNG(input.files[0]);
              input.value = '';
            }} />
          </label>
        {/if}
      </div>
      <div class="shelf-actions">
        <button class="primary" disabled={busy || (!png && !text.trim())}>{t('shelf_save')}</button>
        {#if !png}<button type="button" disabled={busy || !text.trim()} onclick={() => act(() => bridge.copyPlain(text), 'shelf_copied')}>{t('shelf_copy_plain')}</button>{/if}
      </div>
    </form>
  </details>
</div>

<style>
  .shelf-body { min-width: 0; }
  .shelf-fields label { display: grid; gap: 6px; }
  input:not([type="file"]), textarea { min-width: 0; width: 100%; box-sizing: border-box; padding: 8px 10px; color: inherit; font: inherit; background: var(--bg, #181b21); border: 1px solid var(--line, #454a55); border-radius: 6px; }
  textarea { resize: vertical; max-height: 12em; }
  input[type="file"] { max-width: 100%; color: inherit; font: inherit; }
  .shelf-actions, .shelf-attachment { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
  .shelf-notice { min-height: 1.5em; margin: 7px 0; font-size: .9em; }
  .shelf-search-row { display: flex; align-items: end; gap: 8px; flex-wrap: wrap; }
  .shelf-search { display: grid; flex: 1 1 15rem; min-width: 0; gap: 6px; }
  .shelf-hint { margin: 6px 0; opacity: .75; font-size: .85em; }
  .shelf-add { border-top: 1px solid var(--line, #454a55); padding-top: 8px; }
  .shelf-add summary { cursor: pointer; }
  .shelf-add form { margin-top: 12px; }
  .shelf-star { min-width: 36px; font-size: 1.15em; }
  [aria-pressed="true"] { border-color: var(--accent, #a997d9); color: var(--accent, #cdb7ff); }
  .shelf-items { margin: 0; padding: 0; list-style: none; }
  .confirm-share { flex-basis:100%; display:flex; flex-wrap:wrap; gap:6px; align-items:center; color:#d1b6ff; font-size:13px; }
  .confirm-share span { flex:1 1 150px; overflow-wrap:anywhere; }
  li button { padding:7px 10px; }
  li { display: flex; flex-wrap:wrap; gap: 8px; align-items: center; padding: 8px 0; border-bottom: 1px solid var(--line, #454a55); }
  .shelf-item-summary { flex: 1; min-width: 0; }
  .shelf-item-summary :is(strong, span) { display: block; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .shelf-item-summary span { opacity: .75; font-size: .88em; }
</style>
