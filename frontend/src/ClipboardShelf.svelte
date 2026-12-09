<script>
  import { onMount } from 'svelte';

  let { bridge, t } = $props();
  let query = $state('');
  let title = $state('');
  let text = $state('');
  let png = $state('');
  let filename = $state('');
  let items = $state([]);
  let notice = $state('');
  let listError = $state('');
  let loading = $state(true);
  let busy = $state(false);
  let timer;
  let revision = 0;
  let active = true;
  const maxPNG = 8 * 1024 * 1024;

  async function refresh() {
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
      notice = ['invalid', 'full', 'missing', 'update_agent'].includes(code)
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

  async function remove(id) {
    if (await act(() => bridge.remove(id), 'shelf_deleted')) await refresh();
  }
</script>

<div class="dlg-head"><h2 id="clipboard-shelf-title">{t('shelf_title')}</h2><p>{t('shelf_help')}</p></div>
<div class="dlg-body shelf-body">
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
  <p class="shelf-notice" role="status">{notice ? t(notice) : ''}</p>
  <section aria-label={t('shelf_saved_items')}>
    <label class="shelf-search">{t('shelf_search')}
      <input type="search" bind:value={query} oninput={searchChanged} maxlength="128" />
    </label>
    {#if listError}
      <p role="status">{t(listError)}</p>
      <button onclick={refresh}>{t('shelf_retry')}</button>
    {:else if loading}<p role="status">{t('shelf_loading')}</p>
    {:else if items.length === 0}<p>{t(query.trim() ? 'shelf_no_matches' : 'shelf_empty')}</p>
    {:else}
      <ul class="shelf-items">
        {#each items as item (item.id)}
          {@const name = item.title || (item.kind === 'png' ? t('shelf_image') : item.preview)}
          <li>
            <div class="shelf-item-summary">
              <strong>{name}</strong>
              {#if item.title}<span>{item.kind === 'png' ? t('shelf_image') : item.preview}</span>{/if}
            </div>
            <button disabled={busy} aria-label={t('shelf_copy') + ' · ' + name} onclick={() => act(() => bridge.copy(item.id), 'shelf_copied')}>{t('shelf_copy')}</button>
            <button disabled={busy} aria-label={t('shelf_delete') + ' · ' + name} onclick={() => remove(item.id)}>{t('shelf_delete')}</button>
          </li>
        {/each}
      </ul>
    {/if}
  </section>
</div>

<style>
  .shelf-body { min-width: 0; }
  .shelf-fields label { display: grid; gap: 6px; }
  input:not([type="file"]), textarea { min-width: 0; width: 100%; box-sizing: border-box; padding: 8px 10px; color: inherit; font: inherit; background: var(--bg, #181b21); border: 1px solid var(--line, #454a55); border-radius: 6px; }
  textarea { resize: vertical; max-height: 12em; }
  input[type="file"] { max-width: 100%; color: inherit; font: inherit; }
  .shelf-actions, .shelf-attachment { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
  .shelf-notice { min-height: 1.5em; margin: 7px 0; font-size: .9em; }
  section { border-top: 1px solid var(--line, #454a55); padding-bottom: 3px; }
  .shelf-search { display: grid; gap: 6px; }
  .shelf-items { margin: 0; padding: 0; list-style: none; }
  li { display: flex; gap: 8px; align-items: center; padding: 8px 0; border-bottom: 1px solid var(--line, #454a55); }
  .shelf-item-summary { flex: 1; min-width: 0; }
  .shelf-item-summary :is(strong, span) { display: block; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .shelf-item-summary span { opacity: .75; font-size: .88em; }
</style>
