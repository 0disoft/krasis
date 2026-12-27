<script>
  let { peers, model, t } = $props();
  let rows = $state(null);
  let saving = $state(false), modeFailed = $state(false);
  async function setMode() {
    if (saving) return;
    saving = true;
    try { modeFailed = !await model.setOnly(!model.only); }
    finally { saving = false; }
  }
  const duplicate = $derived(rows?.some((r,i) => r.peer && rows.some((x,j) => i!==j && x.peer && (x.peer===r.peer || x.key===r.key))));
  function edit() {
    const next = Object.entries(model.keys ?? {}).map(([key,peer]) => ({key,peer}));
    for (let i=1; next.length<3; i++) if (!next.some(x=>x.key===String(i))) next.push({key:String(i),peer:''});
    rows = next;
  }
  async function save() {
    if (saving || duplicate) return;
    saving = true;
    try {
      if (await model.save(Object.fromEntries(rows.filter(x=>x.peer).map(x=>[x.key,x.peer])))) rows=null;
    } finally { saving=false; }
  }
</script>
<section aria-labelledby="input-shortcuts-title">
  <div class="heading-row">
    <h3 id="input-shortcuts-title">{t('keys_title')}</h3>
    {#if model.code === 'load_failed'}
      <button onclick={model.reload}>{t('refresh')}</button>
    {:else if !rows}
      <button disabled={!model.code} onclick={edit}>{t('ws_edit')}</button>
    {/if}
  </div>
  <p>{t('keys_help')}</p>
  <label><input type="checkbox" checked={!!model.only}
    disabled={saving || !!rows || !model.setOnly || (!model.only && !Object.keys(model.keys ?? {}).length)}
    onchange={e => { e.currentTarget.checked = !!model.only; void setMode(); }} /> {t('shortcut_mode')}</label>
  {#if modeFailed}<p role="alert">{t('keys_failed')}</p>{/if}
  {#if rows}
    {#each rows as row}
      <div>Ctrl + Alt +
        <select aria-label={t('keys_digit')} bind:value={row.key} disabled={saving}>
          {#each '123456789'.split('') as digit}<option value={digit}>{digit}</option>{/each}
        </select>
        <select aria-label={t('peer')} bind:value={row.peer} disabled={saving}>
          <option value="">{t('keys_off')}</option>
          {#if row.peer && !peers.some(p=>p.fingerprint===row.peer)}<option value={row.peer}>{t('workspace_unavailable_peer')}</option>{/if}
          {#each peers as p}<option value={p.fingerprint}>{p.alias}</option>{/each}
        </select>
      </div>
    {/each}
    {#if duplicate}<p>{t('keys_duplicate')}</p>{/if}
    <button class="primary" disabled={saving || duplicate || (model.only && !rows.some(r => r.peer))} onclick={save}>{t('device_group_save')}</button>
    <button disabled={saving} onclick={() => rows=null}>{t('cancel')}</button>
  {:else}
    {#each Object.entries(model.keys ?? {}) as [key,id]}
      <p>Ctrl + Alt + {key} → <bdi>{peers.find(p=>p.fingerprint===id)?.alias ?? t('workspace_unavailable_peer')}</bdi></p>
    {/each}
  {/if}
  {#if model.code === 'load_failed'}
    <p role="alert">{t('prefs_unavailable')}</p>
  {:else if model.code && model.code!=='ok'}<p role="status">{t(model.code==='portal' ? 'keys_portal' : 'keys_failed')}</p>{/if}
</section>
<style>
  section { margin-top:10px; padding-top:12px; border-top:1px solid var(--line); }
  .heading-row { justify-content:space-between; }
  h3 { font-size:15px; margin:0; }
  p { margin:6px 0; color:var(--muted); font-size:13px; overflow-wrap:anywhere; }
  div { display:flex; gap:6px; align-items:center; margin-bottom:8px; }
  select:last-child { flex:1; min-width:0; }
</style>
