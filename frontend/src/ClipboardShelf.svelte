<script>
  import { onMount, tick } from 'svelte';
  import { SvelteMap, SvelteSet } from 'svelte/reactivity';

  import RecentClipboard from './RecentClipboard.svelte';
  import ShelfOrganizer from './ShelfOrganizer.svelte';

  let { bridge, t, textOnly = false, initialPeer = '', peer = '', alias = '', peers, offers, pollOffers, quickAction, canSwitchInput, canDisconnect } = $props();
  let destination = $state('');
  const sent = new SvelteSet();
  let pendingShare = $state(null);
  let editing = $state('');
  let labelsUnavailable = $state(false);
  let folder = $state('');
  let category = $state('');
  // A filtered search omits other folders and may omit the renamed item itself.
  const folderByID = new SvelteMap();
  const folders = $derived([...new Set(folderByID.values())].sort());
  let preview = $state('');
  let thumbnail = $state('');
  let previewRead = 0;
  let recent = $state(null);
  const chosen = $derived(peers.find(p => p.fingerprint === destination));
  const direct = $derived(!!peer && peer === destination && !!alias);
  const recipient = $derived(direct ? alias : chosen?.alias);
  const canSend = $derived(!!recipient && (direct || chosen?.online));

  function allowed(item) { return canSend && !(direct && textOnly && item.kind === 'png'); }
  $effect(() => {
    if (pendingShare && (!allowed(pendingShare) || pendingShare.peer !== destination ||
        pendingShare.alias !== recipient || pendingShare.direct !== direct)) pendingShare = null;
  });

  async function showPreview(id) {
    const read = ++previewRead;
    preview = id;
    thumbnail = '';
    if (!id) return;
    try {
      const image = await bridge.thumbnail(id);
      if (!active || read !== previewRead) return;
      if (image) { thumbnail = image; return; }
    } catch {}
    if (active && read === previewRead) { preview = ''; notice = 'shelf_error_unavailable'; }
  }

  function reveal(node) {
    const observer = new ResizeObserver(() => node.scrollIntoView({ block:'nearest' }));
    observer.observe(node);
    return { destroy:() => observer.disconnect() };
  }

  function review(item) {
    if (!allowed(item)) return;
    pendingShare = { kind:item.kind, id:item.id, peer:destination, alias:recipient, direct };
    if (item.kind === 'png' && preview !== item.id) void showPreview(item.id);
  }

  async function confirmShare() {
    const target = pendingShare;
    pendingShare = null;
    if (busy || !target || !visibleItems.some(item => item.id === target.id && item.kind === target.kind) ||
        (target.kind === 'png' && (!thumbnail || preview !== target.id)) || !allowed(target) || target.peer !== destination || target.alias !== recipient || target.direct !== direct) return;
    const ok = target.direct
      ? await act(() => bridge.share(target.id, target.peer), 'shelf_queued')
      : await act(() => bridge.offer(target.id, target.peer), 'shelf_offered');
    if (ok && active) sent.add(target.peer + ':' + target.id);
  }

  async function decide(o, accept) {
    await act(() => bridge.decide(o.peer, o.id, accept), accept ? 'shelf_copied' : 'shelf_declined');
    await pollOffers();
  }

  async function organize(id, labels) {
    if (await act(() => bridge.labels(id, labels), 'shelf_saved')) {
      folderRead = 0;
      if (labels.folder) folderByID.set(id, labels.folder);
      else folderByID.delete(id);
      folder = category = '';
      await refresh();
    }
  }

  async function loadRecent() {
    try {
      const result = await bridge.history();
      if (active) recent = (result.transfers?.history ?? []).filter(j => j.state === 'COMPLETED' && j.directory && j.finishedMillis)
        .sort((a,b) => b.finishedMillis - a.finishedMillis)[0];
    } catch { /* Optional shortcut. File history remains available in Files. */ }
  }
  let selected = $state([]), selecting = $state(false), confirming = $state(false), reviewedIDs = $state("");
  let duplicate = $state.raw();
  const checked = $derived(visibleItems.filter(item => !item.favorite && selected.includes(item.id)).map(item => item.id));
  async function toggleExpiry(item) {
    if (await act(() => bridge.temporary(item.id,!item.expires),'shelf_saved')) await refresh();
  }
  async function deleteSelection() {
    if (!confirming || reviewedIDs !== checked.join()) { reviewedIDs = checked.join(); confirming = true; return; }
    const ids = [...checked];
    if (await act(() => bridge.removeSelected(ids), 'shelf_deleted')) {
      folderRead = 0;
      for (const id of ids) folderByID.delete(id);
      selecting = false;
      await refresh();
    }
    confirming = false;
  }
  let query = $state('');
  let favoritesOnly = $state(false);
  let favoritesUnavailable = $state(false);
  let title = $state('');
  let composing = $state(false);
  let titleInput;
  async function toggleEditor() {
    composing = !composing;
    await tick();
    if (composing) titleInput?.focus();
    else searchInput?.focus();
  }
  let text = $state('');
  let png = $state('');
  let filename = $state('');
  let items = $state([]);
  let usage = $state(''), byUse = $state(false), used = $state([]);
  let notice = $state('');
  let listError = $state('');
  let loading = $state(true);
  let busy = $state(false);
  let searchInput = $state.raw();
  let resultList = $state.raw();
  const usageOrder = $derived(new Map(used.map((id, index) => [id, index])));
  const sortedItems = $derived(byUse ? [...items].sort((a,b) =>
    Number(!!b.favorite) - Number(!!a.favorite) || (usageOrder.get(b.id) ?? -1) - (usageOrder.get(a.id) ?? -1)) : items);
  const visibleItems = $derived(sortedItems.filter(item => (!favoritesOnly || item.favorite) &&
    (!folder || item.folder === folder) && (!category || (['png','text'].includes(category) ? item.kind === category : item.category === category))));
  let focusID = $state('');
  const focused = $derived(visibleItems.find(item => item.id === focusID) ?? visibleItems[0]);
  function pick(id) {
    if (focused?.id !== id) {
      pendingShare = null;
      editing = '';
      void showPreview('');
    }
    focusID = id;
  }

  let timer;
  let revision = 0;
  let folderRead = 0;
  let active = true;
  const maxPNG = 8 * 1024 * 1024;

  async function refresh() {
    selected = [];
    confirming = false;
    pendingShare = null;
    editing = '';
    void showPreview('');
    const read = ++revision;
    const search = query;
    loading = true;
    listError = '';
    try {
      // List counts code points. Never query or copy from a truncated prefix.
      if (search.length > 256 || Array.from(search).length > 128) {
        listError = 'shelf_query_too_long';
        return;
      }
      // A search supersedes visible rows, but only a full list or a local
      // folder change supersedes a pending folder index.
      if (!search.trim()) folderRead = read;
      const result = await bridge.list(search);
      if (!active) return;
      if (folderRead === read && result.code === 'ok') {
        folderByID.clear();
        for (const item of result.items ?? []) if (item.folder) folderByID.set(item.id, item.folder);
      }
      if (read !== revision) return;
      if (result.code !== 'ok') {
        listError = 'shelf_error_unavailable';
        return;
      }
      items = result.items ?? [];
      usage = Number.isInteger(result.count) && Number.isInteger(result.bytes)
        ? result.count+' / 100 · '+(result.bytes / 1048576).toFixed(2)+' / 16 MiB' : '';
      labelsUnavailable = !!result.labelsUnavailable;
      if (labelsUnavailable || !folders.includes(folder)) folder = '';
      if (labelsUnavailable && !['png','text'].includes(category)) category = '';
      favoritesUnavailable = result.favoritesUnavailable === true;
      if (favoritesUnavailable) favoritesOnly = false;
    } catch {
      if (active && read === revision) listError = 'shelf_error_unavailable';
    } finally {
      if (active && read === revision) loading = false;
    }
  }

  let shortcut = $state(''), binding = $state(false);
  let shortcutFailed = $state(false);
  const shortcutEnabled = $derived(['ok','portal'].includes(shortcut));
  async function bindShortcut(input) {
    binding = true;
    try {
      const code = await bridge.shortcut(input.checked);
      shortcutFailed = code === 'unavailable';
      if (!shortcutFailed) shortcut = code;
    } catch { shortcutFailed = true; }
    finally {
      input.checked = shortcutEnabled;
      binding = false;
    }
  }
  onMount(() => {
    bridge.shortcutStatus.then(code => { if (active) shortcut = code; });
    destination = initialPeer || peer || '';
    void loadRecent();
    void refresh();
    return () => { active = false; clearTimeout(timer); };
  });

  function searchChanged() {
    focusID = '';
    ++revision;
    loading = true;
    clearTimeout(timer);
    timer = setTimeout(refresh, 180);
  }

  function shelfError(code) {
    return ['invalid', 'full', 'missing', 'update_agent', 'share_update', 'rejected', 'offer_unavailable'].includes(code)
      ? 'shelf_error_' + code : 'shelf_error_unavailable';
  }

  function folderError(code) {
    return ['folder_unavailable', 'folder_open_failed'].includes(code)
      ? 'device_file_error_' + code : 'device_file_error_unavailable';
  }

  async function act(run, success, failure = shelfError) {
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
      notice = failure(code);
    } catch {
      if (active) notice = failure('unavailable');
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

  function textTooLong(value) {
    return value.length > 65536 || new TextEncoder().encode(value).length > 65536;
  }

  function copyPlain() {
    if (textTooLong(text)) {
      notice = 'shelf_error_invalid';
      return;
    }
    void act(() => bridge.copyPlain(text), 'shelf_copied');
  }

  async function save(event) {
    event.preventDefault();
    // Native maxlength counts UTF-16 units and silently truncates pasted content.
    if (Array.from(title.trim()).length > 80 || (!png && textTooLong(text))) {
      notice = 'shelf_error_invalid';
      return;
    }
    const draft = { title, text: png ? '' : text, png: png || null };
    if (duplicate?.text !== draft.text || duplicate?.png !== draft.png) {
      if (busy) return;
      busy = true;
      try {
        if (await bridge.check(draft) === 'duplicate') { duplicate = draft; return; }
      } catch { /* Older bridges still validate the save. */ }
      finally { busy = false; }
      if (!active || title !== draft.title || text !== draft.text && !png || (png || null) !== draft.png) return;
    }
    duplicate = undefined;
    if (!(await act(() => bridge.save(draft), 'shelf_saved'))) return;
    composing = false;
    searchInput?.focus();
    title = '';
    text = '';
    png = '';
    filename = '';
    folder = category = query = '';
    favoritesOnly = false;
    clearTimeout(timer);
    await refresh();
  }

  async function savedRecent() {
    folder = category = query = '';
    favoritesOnly = byUse = false;
    clearTimeout(timer);
    await refresh();
  }

  async function copyResult(id) {
    pendingShare = null;
    const ok = await act(() => bridge.copy(id), 'shelf_copied');
    if (ok && active) used = [...used.filter(key => key !== id),id].slice(-100);
    return ok;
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
    if (event.key === 'ArrowRight' && event.currentTarget !== searchInput) {
      event.preventDefault();
      resultList.closest('.shelf-items')?.querySelector('.item-actions .primary')?.focus();
      return;
    }
    if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp') return;
    const up = event.key === 'ArrowUp';
    const row = event.currentTarget.closest('li');
    if (!row && up) return;
    const next = !row ? resultList?.firstElementChild :
      up ? row.previousElementSibling : row.nextElementSibling;
    const target = next?.querySelector('[data-shelf-copy]') ?? (up ? searchInput : null);
    if (target) {
      event.preventDefault();
      target.focus();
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
    if (await act(() => bridge.remove(id), 'shelf_deleted')) {
      folderRead = 0;
      folderByID.delete(id);
      await refresh();
    }
  }
</script>

<div class="dlg-head shelf-head">
  <div><h2 id="clipboard-shelf-title">{t('shelf_title')}</h2><p>{t('shelf_help')}</p></div>
  <button aria-expanded={composing} aria-controls="shelf-editor" disabled={busy} onclick={toggleEditor}>{t(composing ? 'cancel' : 'shelf_add_item')}</button>
</div>
<div class="dlg-body shelf-body">
  <section aria-label={t('shelf_saved_items')}>
    {#each offers as o (o.peer + o.id)}
      <div class="tools incoming">
        <bdi>{peers.find(p => p.fingerprint === o.peer)?.alias} · {o.peer.slice(0,8)}</bdi>
        <span>{t(o.kind === 'png' ? 'shelf_image' : 'shelf_text')} · {o.size} B</span>
        <button disabled={busy} onclick={() => decide(o,true)}>{t('shelf_accept')}</button>
        <button disabled={busy} onclick={() => decide(o,false)}>{t('shelf_decline')}</button>
      </div>
    {/each}
    <div class="shelf-add" id="shelf-editor" hidden={!composing}>
      <form onsubmit={save}>
        <div class="shelf-fields">
          <label>{t('shelf_name')}<input bind:this={titleInput} bind:value={title} disabled={busy} /></label>
          {#if png}
            <div class="shelf-attachment">
              <img src={'data:image/png;base64,' + png} alt={filename || t('shelf_image')} /><span>{filename || t('shelf_image')}</span>
              <button type="button" disabled={busy} onclick={() => { png = ''; filename = ''; }}>{t('shelf_remove_image')}</button>
            </div>
          {:else}
            <label>{t('shelf_content')}<textarea bind:value={text} onpaste={paste} rows="3" disabled={busy} placeholder={t('shelf_paste')}></textarea></label>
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
          {#if duplicate && duplicate.text === (png ? '' : text) && duplicate.png === (png || null)}<p role="status">{t('shelf_duplicate')}</p>{/if}
          <button class="primary" disabled={busy || (!png && !text.trim())}>{t('shelf_save')}</button>
          {#if !png}<button type="button" disabled={busy || !text.trim()} onclick={copyPlain}>{t('shelf_copy_plain')}</button>{/if}
        </div>
      </form>
    </div>
    {#if usage}<small>{usage}</small>{/if}
    {#if used.length}<button aria-pressed={byUse} onclick={() => byUse = !byUse}>{t('shelf_by_use')}</button>{/if}
    <div class="shelf-search-row">
      <label class="shelf-search">
        <input aria-label={t('shelf_search')} placeholder={t('shelf_search')} data-shelf-search type="search" bind:this={searchInput} bind:value={query} oninput={searchChanged} onkeydown={resultKeys} />
      </label>
      <button type="button" class="shelf-favorites" aria-pressed={favoritesOnly} disabled={favoritesUnavailable} onclick={() => { pendingShare = null; favoritesOnly = !favoritesOnly; }}>{t('shelf_favorites')}</button>
      <select aria-label={t('shelf_type')} bind:value={category} onchange={() => pendingShare = null}>
        <option value="">{t('shelf_all')}</option>
        <option value="text">{t('shelf_text')}</option><option value="phrase">{t('shelf_phrase')}</option><option value="code">{t('shelf_code')}</option><option value="png">{t('shelf_image')}</option>
      </select>
      {#if folders.length}
        <select aria-label={t('shelf_folder')} bind:value={folder} onchange={() => pendingShare = null}>
          <option value="">{t('shelf_folders')}</option>
          {#each folders as f}<option value={f}>{f}</option>{/each}
        </select>
      {/if}
      {#if recent}<button title={recent.name} onclick={() => act(async () => (await bridge.openFolder(recent.peer, recent.id)).code, '', folderError)}>{t('shelf_recent')}</button>{/if}
    </div>

    {#if labelsUnavailable}<p role="status">{t('shelf_labels_unavailable')}</p>{/if}
    {#if favoritesUnavailable}<p role="status">{t('shelf_favorites_unavailable')}</p>{/if}
    {#if listError}
      <p role="status">{t(listError)}</p>
      {#if listError !== 'shelf_query_too_long'}<button onclick={refresh}>{t('shelf_retry')}</button>{/if}
    {:else if loading}<p role="status">{t('shelf_loading')}</p>
    {:else if visibleItems.length === 0}<p>{t(query.trim() || category || folder ? 'shelf_no_matches' : favoritesOnly ? 'shelf_no_favorites' : 'shelf_empty')}</p>
    {:else}
      <div class="result-tools">
        <span>{t('shelf_copy_shortcut')}</span>
        {#if !favoritesUnavailable}
          <button disabled={busy} onclick={() => { selecting = !selecting; selected = []; confirming = false; }}>{selecting ? t('cancel') : t('shelf_select')}</button>
          {#if selecting && checked.length}
            <button disabled={busy} onclick={deleteSelection}>{confirming && reviewedIDs === checked.join() ? t('shelf_confirm_many') : t('shelf_delete')} · {checked.length}</button>
          {/if}
        {/if}
      </div>
      <div class="shelf-items">
        <ul bind:this={resultList} aria-label={t('shelf_saved_items')}>
          {#each visibleItems as item (item.id)}
            {@const name = item.title || (item.kind === 'png' ? t('shelf_image') : item.preview)}
            <li>
              {#if selecting && !item.favorite}
                <input type="checkbox" disabled={busy} aria-label={name} value={item.id} bind:group={selected} onchange={() => { confirming = false; pick(item.id); }} />
              {/if}
              <button class="shelf-item-summary" data-shelf-copy={item.id} aria-current={focused?.id === item.id}
                tabindex={focused?.id === item.id ? 0 : -1} aria-controls="shelf-detail" onkeydown={resultKeys} onfocus={() => pick(item.id)} onclick={() => pick(item.id)}>
                <strong>{item.favorite ? '★ ' : ''}<bdi>{name}</bdi></strong>
                <span>{[item.folder, item.kind === 'png' ? t('shelf_image') : item.category ? t('shelf_'+item.category) : t('shelf_text')].filter(Boolean).join(' · ')}</span>
                {#if item.expires}<small>{t('shelf_expires')} · {new Date(item.expires).toLocaleString()}</small>{/if}
              </button>
            </li>
          {/each}
        </ul>
        {#if focused}
          {@const item = focused}
          {@const name = item.title || (item.kind === 'png' ? t('shelf_image') : item.preview)}
          {#key item.id}
            <article id="shelf-detail" aria-label={name}>
              <h3>{item.title || (item.kind === 'png' ? t('shelf_image') : t('shelf_text'))}</h3>
              {#if item.kind === 'text'}<pre class:snippet={item.category === 'code'}>{item.preview}</pre>{/if}
              {#if item.folder || item.tags?.length}<small>{[item.folder, ...(item.tags ?? []).map(tag => '#'+tag)].filter(Boolean).join(' · ')}</small>{/if}
              {#if item.expires}<small>{t('shelf_expires')} · {new Date(item.expires).toLocaleString()}</small>{/if}
              <div class="item-actions">
                {#if item.kind === 'png'}<button disabled={busy} aria-pressed={preview === item.id} onclick={() => { pendingShare = null; showPreview(preview === item.id ? '' : item.id); }}>{t('shelf_preview')}</button>{/if}
                {#if (selecting && !item.favorite || item.expires) && !favoritesUnavailable}
                  <button disabled={busy} onclick={() => toggleExpiry(item)}>{t(item.expires ? 'shelf_keep' : 'shelf_24h')}</button>
                {/if}
                <button disabled={busy || labelsUnavailable} onclick={() => { pendingShare = null; editing = item.id; }}>{t('shelf_organize')}</button>
                <button type="button" class="shelf-star" aria-pressed={!!item.favorite} title={t('shelf_favorite')} aria-label={t('shelf_favorite') + ' · ' + name} disabled={busy || favoritesUnavailable} onclick={() => favorite(item)}>{item.favorite ? '★' : '☆'}</button>
                <button type="button" class="remove" disabled={busy} aria-label={t('shelf_delete') + ' · ' + name} onclick={() => remove(item.id)}>{t('shelf_delete')}</button>
                <button type="button" class="primary" disabled={busy} aria-label={t('shelf_copy') + ' · ' + name} onclick={() => copyResult(item.id)}>{t('shelf_copy')}</button>
                {#if allowed(item)}
                  {@const shareLabel = t(sent.has(destination + ':' + item.id) ? 'recent_resend' : 'shelf_share')}
                  <button type="button" disabled={busy} aria-label={shareLabel + ' · ' + name}
                    onclick={() => review(item)}>{shareLabel}</button>
                {/if}
              </div>
              {#if editing === item.id}
                <ShelfOrganizer {item} {folders} {t} {busy} save={organize} cancel={() => editing = ''} />
              {/if}
              {#if preview === item.id && thumbnail}<div class="thumb" use:reveal><img src={'data:image/png;base64,' + thumbnail} alt={name} /></div>{/if}
              {#if pendingShare?.id === item.id && canSend}
                <div class="confirm-share" use:reveal>
                  <span>{t(direct ? 'shelf_confirm_share' : 'shelf_confirm_offer').replace('{device}', () => recipient + ' · ' + destination.slice(0,8))}</span>
                  <button type="button" disabled={busy} onclick={() => pendingShare = null}>{t('shelf_cancel_share')}</button>
                  <button type="button" disabled={busy || (item.kind === 'png' && (!thumbnail || preview !== item.id))} class="primary" onclick={confirmShare}>{t('shelf_send_once')}</button>
                </div>
              {/if}
            </article>
          {/key}
        {/if}
      </div>
    {/if}
    {#if peers.length}
      <div class="tools">
        <select aria-label={t('shelf_target')} bind:value={destination} disabled={busy}>
          <option value="">{t('shelf_target')}</option>
          {#each peers as p}<option value={p.fingerprint}>{p.alias} · {p.fingerprint.slice(0,8)}</option>{/each}
        </select>
        {#if chosen?.deviceFiles}<button onclick={() => quickAction('files', destination)}>{t('shelf_files')}</button>{/if}
        {#if chosen?.online && !chosen.inputConnected}<button disabled={!canSwitchInput} onclick={() => quickAction('connect', destination)}>{t('shelf_connect')}</button>{/if}
        {#if canDisconnect}<button disabled={!canSwitchInput} onclick={() => quickAction('disconnect')}>{t('shelf_disconnect')}</button>{/if}
      </div>
    {/if}
  </section>
  {#if notice}<p class="shelf-notice" role="status" use:reveal>{t(notice)}</p>{/if}
  {#if shortcut}
    <label><input type="checkbox" disabled={binding} checked={shortcutEnabled}
      onchange={e => bindShortcut(e.currentTarget)} /> {t('shelf_global')} · Ctrl + Shift + Y</label>
    {#if shortcutFailed || ['portal','unavailable'].includes(shortcut)}
      <p role="status">{t(!shortcutFailed && shortcut === 'portal' ? 'keys_portal' : 'keys_failed')}</p>
    {/if}
  {/if}
  <RecentClipboard {bridge} {t} {busy} {act} {savedRecent} />

</div>

<style>
  .shelf-body { min-width:0; padding-top:8px; }
  input[type="checkbox"] { width:16px; height:16px; margin:0; flex:none; accent-color:var(--accent); }
  .shelf-body label.shelf-search { margin:0; }
  .shelf-search-row select { max-width:100%; min-height:38px; font-size:14px; }
  .shelf-favorites { min-height:38px; }
  .shelf-body > label { margin:16px 0 0; color:var(--muted); font-size:13px; }
  .shelf-fields label { display: grid; gap: 6px; }
  input:not([type="file"], [type="checkbox"]), textarea { min-width: 0; width: 100%; box-sizing: border-box; padding: 8px 10px; color: inherit; font: inherit; background: var(--bg, #181b21); border: 1px solid var(--line, #454a55); border-radius: 6px; }
  textarea { resize: vertical; max-height: 12em; }
  input[type="file"] { max-width: 100%; color: inherit; font: inherit; }
  .shelf-actions, .shelf-attachment { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
  .shelf-notice { min-height: 1.5em; margin: 7px 0; font-size: .9em; }
  .shelf-search-row { margin-bottom:12px; display: flex; align-items:center; gap: 8px; flex-wrap: wrap; }
  .shelf-search { display: grid; flex: 1 1 15rem; min-width: 0; gap: 6px; }
  .result-tools { display:flex; align-items:center; flex-wrap:wrap; gap:6px; color:var(--muted); font-size:12px; }
  .result-tools span { margin-inline-end:auto; }
  .result-tools button { padding:5px 8px; font-size:13px; background:var(--panel); }
  .shelf-add { margin-bottom:10px; color:#d9c6ff; }
  .shelf-head { display:flex; align-items:center; gap:12px; justify-content:space-between; }
  .shelf-head button { flex:none; color:#e1d2ff; background:#37304f; font-size:14px; }
  .shelf-search input[type=search] { font-size:16px; padding:11px 14px; }
  @media(min-width:820px) and (min-height:580px) {
    .shelf-body { scroll-padding-block-start:78px; }
    .shelf-search-row { position:sticky; top:-8px; z-index:1; padding-block:8px; background:var(--surface); }
  }
  .shelf-search input::placeholder { color:var(--muted); opacity:1; }
  .shelf-add form { color:#eeeef5; }
  .shelf-star { min-width: 36px; font-size: 1.15em; }
  [aria-pressed="true"] { border-color: var(--accent, #a997d9); color: var(--accent, #cdb7ff); }
  .shelf-items { display:grid; grid-template-columns:minmax(0, 32%) minmax(0,1fr); margin-block:10px; border-block:1px solid var(--line); }
  ul { list-style:none; margin:0; padding:8px 10px 8px 0; max-height:clamp(155px,calc(100dvh - 410px),380px); overflow:auto; }
  li { display:flex; align-items:center; gap:6px; }
  .shelf-item-summary { display:block; text-align:start; padding:10px; background:transparent; width:100%; min-width:0; }
  .shelf-item-summary[aria-current=true] { background:#3b3158; color:#e3d5ff; box-shadow:inset 3px 0 #bb9afa; }
  .shelf-item-summary :is(strong,span) { display:block; overflow:hidden; text-overflow:ellipsis; white-space:nowrap; }
  .shelf-item-summary span,small { color:var(--muted); font-size:12px; font-weight:400; }
  .shelf-item-summary small { color:#f5cb95; }
  .shelf-items button:focus-visible { outline-offset:-2px; }
  article { background:var(--panel); padding:16px 18px; display:flex; flex-direction:column; gap:10px; overflow-wrap:anywhere; }
  h3 { margin:0; font-size:17px; }
  pre { user-select:text; font-family:inherit; font-size:15px; line-height:1.7; }
  pre.snippet { font-family:monospace; }
  .item-actions { display:flex; align-items:center; gap:4px; flex-wrap:wrap; margin-top:auto; }
  .item-actions button { padding:6px 9px; font-size:13px; }
  .item-actions button:not(:hover,.primary) { background:transparent; }
  .item-actions .remove { color:#ffb9bf; }
  .item-actions .primary { margin-inline-start:auto; }
  @media(max-width:600px) {
    .shelf-items { grid-template-columns:100%; }
    article { border:0; border-top:1px solid var(--line); padding:12px 0; }
  }
  .confirm-share { display:flex; flex-wrap:wrap; gap:6px; align-items:center; color:#d1b6ff; font-size:13px; }
  .confirm-share span { flex:1 1 150px; overflow-wrap:anywhere; }
  .tools { display:flex; gap:6px; flex-wrap:wrap; align-items:center; margin:8px 0; }
  .tools :is(select,button) { min-height:36px; padding:6px 9px; max-width:100%; font-size:.9em; }
  .incoming { border-inline-start:3px solid var(--accent); padding-inline-start:12px; overflow-wrap:anywhere; }
  img { max-width:100%; max-height:160px; }
  .thumb,pre { margin:0; white-space:pre-wrap; overflow-wrap:anywhere; min-width:0; }
</style>
