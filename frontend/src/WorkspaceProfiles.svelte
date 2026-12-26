<script>
  import { visibleWorkspaceIds, workspaceModes, workspaceName, deviceName } from './workspace-profiles.js';
  import ProfileBackup from "./ProfileBackup.svelte";
  let { suggestion, dismiss, profiles, digest, preview, peers, change, busy, status, t } = $props();
  let draft = $state(null);
  let removal = $state.raw(null);
  const removing = $derived(removal !== null && removal === profiles);
  const active = $derived(profiles?.active);
  const space = $derived(profiles?.spaces?.[active]);
  const custom = $derived(Object.keys(profiles?.spaces ?? {}).filter(id => !workspaceModes.some(([key]) => id === key)));
  const name = id => workspaceName(profiles,id,t);
  const available = $derived(peers.filter(p => draft && draft.members[p.fingerprint] !== undefined));

  // Match validGroupName's Unicode code point limit without truncating pasted labels.
  const tooLong = value => Array.from(value.trim()).length > 48;
  const invalidLength = $derived(draft && (tooLong(draft.name) || Object.values(draft.members).some(tooLong)));
  const invalidName = $derived.by(() => {
    if (!draft) return false;
    const label = draft.name.trim().toLowerCase();
    if (!label) return !['HOME','STUDY'].includes(draft.id);
    return visibleWorkspaceIds(profiles).some(id =>
      id !== draft.id && name(id).toLowerCase() === label);
  });
  function edit(existing) {
    removal = null;
    const source = existing ? space : null;
    draft = { id:existing ? active : '', name:source?.name ?? '',
      members:{...source?.members}, targets:{inputPeer:'',filePeer:'', ...source?.targets} };
  }
  function toggle(id, enabled) {
    if (enabled) draft.members[id] = '';
    else {
      delete draft.members[id];
      for (const key of ['inputPeer','filePeer']) if (draft.targets[key] === id) draft.targets[key] = '';
    }
  }
  async function save(event) {
    event.preventDefault();
    if (invalidName || invalidLength || busy) return;
    const {id,name,members,targets} = $state.snapshot(draft);
    for (const key of Object.keys(members)) members[key] = members[key].trim();
    if (await change('save',id,{name:name.trim(),members,targets})) draft = null;
  }
</script>

<section aria-labelledby="workspace-profile-title">
  <h3 id="workspace-profile-title">{t('workspace_profile')}</h3>
  {#if profiles}
    {#if !draft}
      <p>{t('ws_defaults_hint')}</p>
      <div class="row">
        <select aria-label={t('workspace_profile_active')} value={active} disabled={busy} onchange={event => {
          const mode = event.currentTarget.value;
          event.currentTarget.value = active;
          removal = null;
          void change('select',mode);
        }}>
          {#each visibleWorkspaceIds(profiles) as id}
            <option value={id}>{name(id)}</option>
          {/each}
        </select>
        <button disabled={busy || custom.length >= 16} onclick={() => edit(false)}>＋ {t('ws_add')}</button>
        {#if space}<button disabled={busy} onclick={() => edit(true)}>{t('ws_edit')}</button>{/if}
        {#if custom.includes(active)}
          <button disabled={busy} onclick={() => removal = removing ? null : profiles}>{t('ws_delete')}</button>
        {/if}
      </div>
      {#if digest && preview}
        {#key digest}<ProfileBackup {profiles} {digest} {preview} {change} {busy} {t} {peers} />{/key}
      {/if}
      {#if removing}
        <p>{t('ws_confirm')}</p>
        <button disabled={busy} onclick={async () => { if (removing && await change('remove',removal.active)) removal = null; }}>{t('ws_delete')}</button>
        <button disabled={busy} onclick={() => removal = null}>{t('cancel')}</button>
      {:else if suggestion}
        <button class="suggest" disabled={busy} onclick={() => change('select',suggestion)}>{t('ws_suggest')} · {name(suggestion)} →</button>
        <button onclick={dismiss}>{t("cancel")}</button>
      {/if}
      {#if space}
        {#each ['inputPeer','filePeer'] as key}
          {@const target = peers.find(p => p.fingerprint === space.targets[key])}
          <p>{t(key === 'inputPeer' ? 'workspace_input_target' : 'workspace_file_target')} ·
            {target ? deviceName(target,profiles) : t(space.targets[key] ? 'workspace_unavailable_peer' : 'workspace_no_default')}</p>
        {/each}
      {/if}
    {:else}
      <form onsubmit={save}>
        <label>{t('ws_name')}<input bind:value={draft.name} required={!['HOME','STUDY'].includes(draft.id)} placeholder={name(draft.id)} disabled={busy}/></label>
        {#if invalidLength || (invalidName && draft.name.trim())}<p role="status">{t('workspace_profile_invalid')}</p>{/if}
        <p>{t('ws_members')}</p>
        {#each peers as peer (peer.fingerprint)}
          {@const id = peer.fingerprint}
          {@const checked = draft.members[id] !== undefined}
          <div class="row">
            <label><input type="checkbox" {checked} disabled={busy} onchange={e => toggle(id,e.currentTarget.checked)}/>{peer.alias}</label>
            {#if checked}<input aria-label={t('ws_alias')+' · '+peer.alias} placeholder={t('ws_alias')} bind:value={draft.members[id]} disabled={busy}/>{/if}
          </div>
        {/each}
        {#each Object.keys(draft.members).filter(id => !peers.some(p => p.fingerprint===id)) as id}
          <label><input type="checkbox" checked disabled={busy} onchange={() => toggle(id,false)}/>{t('workspace_unavailable_peer')} · {id.slice(0,8)}</label>
        {/each}
        {#each ['inputPeer','filePeer'] as key}
          <label>{t(key === 'inputPeer' ? 'workspace_input_target' : 'workspace_file_target')}
            <select bind:value={draft.targets[key]} disabled={busy}>
              <option value="">{t('workspace_no_default')}</option>
              {#if draft.targets[key] && !available.some(p=>p.fingerprint===draft.targets[key])}<option value={draft.targets[key]}>{t('workspace_unavailable_peer')}</option>{/if}
              {#each available as p}<option value={p.fingerprint}>{draft.members[p.fingerprint] ? draft.members[p.fingerprint]+' · ' : ''}{p.alias}</option>{/each}
            </select>
          </label>
        {/each}
        <div class="row">
          <button class="primary" disabled={busy || invalidName || invalidLength}>{t('device_group_save')}</button>
          <button type="button" disabled={busy} onclick={() => draft=null}>{t('cancel')}</button>
        </div>
      </form>
    {/if}
  {/if}
  {#if status && !(draft && status==='saved')}<p role="status">{t('workspace_profile_' + status)}</p>{/if}
</section>

<style>
  section { margin-bottom:14px; padding-top:12px; border-top:1px solid var(--line); overflow-wrap:anywhere; }
  h3 { margin:0 0 8px; font-size:15px; }
  .row,label { display:flex; align-items:center; gap:8px; flex-wrap:wrap; }
  form { display:grid; gap:10px; grid-template-columns:minmax(0,1fr); }
  select,input,button { max-width:min(100%,245px); min-width:0; }
  .suggest { color:#cdb4ff; margin-top:8px; white-space:normal; max-width:100%; }
  p { margin:6px 0 0; color:var(--muted); font-size:13px; }
</style>
