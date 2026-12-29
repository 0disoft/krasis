<script>
  import { untrack } from 'svelte';
  let { item, folders, t, busy, save, cancel } = $props();
  let name = $state(untrack(() => item.title ?? ''));
  let folder = $state(untrack(() => item.folder ?? ''));
  let tags = $state(untrack(() => item.tags?.join(', ') ?? ''));
  let category = $state(untrack(() => item.category ?? ''));
  function submit(event) {
    event.preventDefault();
    save(item.id, { name:name.trim(), folder:folder.trim(), tags:tags.split(',').map(s => s.trim()).filter(Boolean), category });
  }
</script>
<form onsubmit={submit}>
  <label>{t('shelf_name')}<input disabled={busy} bind:value={name} /></label>
  <label>{t('shelf_folder')}<input disabled={busy} list="shelf-folders" bind:value={folder} /></label>
  <datalist id="shelf-folders">{#each folders as f}<option value={f}>{f}</option>{/each}</datalist>
  <label>{t('shelf_tags')}<input disabled={busy} bind:value={tags} /></label>
  {#if item.kind === 'text'}
    <label>{t('shelf_type')}<select disabled={busy} bind:value={category}>
      <option value="">{t('shelf_text')}</option><option value="phrase">{t('shelf_phrase')}</option><option value="code">{t('shelf_code')}</option>
    </select></label>
  {/if}
  <div><button class="primary" disabled={busy}>{t('shelf_save')}</button>
    <button type="button" disabled={busy} onclick={cancel}>{t('shelf_cancel_share')}</button></div>
</form>
<style>
  form { flex-basis:100%; display:grid; grid-template-columns:repeat(auto-fit,minmax(min(100%,220px),1fr)); gap:10px; align-items:end; }
  label { display:grid; gap:5px; min-width:0; font-size:.9em; }
  input,select { padding:8px; min-width:0; font:inherit; color:inherit; background:var(--bg,#181b21); border:1px solid var(--line,#454a55); border-radius:6px; }
</style>
