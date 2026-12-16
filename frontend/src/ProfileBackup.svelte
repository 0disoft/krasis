<script>
  import { workspaceName } from './workspace-profiles.js';
  let history = $state.raw([]);
  let { profiles, digest, preview, change, busy, t, peers } = $props();
  let pending = $state(false), reviewed = $state.raw(), failed = $state(false);
  async function check() {
    if (pending || busy) return;
    pending = true;
    failed = false;
    reviewed = undefined;
    try {
      const v = await preview();
      if (v?.code !== 'ok' || !v.profiles?.spaces || !/^[a-f0-9]{64}$/.test(v.digest)) throw new Error();
      history = [v,...(v.older ?? [])];
      reviewed = v;
    } catch { failed = true; }
    finally { pending = false; }
  }
  async function apply(action) {
    if (pending || busy) return;
    pending = true;
    failed = false;
    try { await change(action,digest,reviewed?.digest); }
    finally { reviewed = undefined; pending = false; }
  }
  function name(id) {
    return id ? peers.find(p => p.fingerprint === id)?.alias ?? t('workspace_unavailable_peer') : t('workspace_no_default');
  }
</script>
<details>
  <summary>{t('backup_title')}</summary>
  <p>{t('backup_help')}</p>
  <button disabled={busy || pending} onclick={() => apply('backup')}>{t('backup_save')}</button>
  <button disabled={busy || pending} onclick={check}>{t('backup_review')}</button>
  {#if failed}<p role="status">{t('workspace_profile_unavailable')}</p>{/if}
  {#if reviewed}
    {#if history.length > 1}
      <select aria-label={t('backup_title')} value={reviewed.digest}
        onchange={event => reviewed = history.find(v => v.digest === event.currentTarget.value)}>
        {#each history as entry,index}
          <option value={entry.digest}>#{index+1} · {workspaceName(entry.profiles,entry.profiles.active,t)} · {entry.digest.slice(0,8)}</option>
        {/each}
      </select>
    {/if}
    {#each Object.keys(profiles.spaces).filter(id => !reviewed.profiles.spaces[id]) as id}
      <p>− <bdi>{workspaceName(profiles,id,t)}</bdi></p>
    {/each}
    <p>{t('workspace_profile_active')} · {workspaceName(profiles,profiles.active,t)} → · <bdi>{workspaceName(reviewed.profiles,reviewed.profiles.active,t)}</bdi></p>
    {#each Object.entries(reviewed.profiles.spaces) as [id,space]}
      {@const old = profiles.spaces[id]}
      <p><bdi>{old ? workspaceName(profiles,id,t)+' → ' : '＋ '}{workspaceName(reviewed.profiles,id,t)}</bdi> · {Object.keys(space.members).length}
        {#each Object.keys(old?.members ?? {}).filter(fp => !(fp in space.members)) as fp}
          <br />− <bdi>{name(fp)}</bdi>
        {/each}
        {#each Object.entries(space.members) as [fp,label]}
          <br /><bdi>{old?.members?.[fp] === undefined ? '＋ ' : ''}{name(fp)} · {old?.members?.[fp] ?? ''} → {label}</bdi>
        {/each}<br />
        {t('workspace_input_target')} · <bdi>{name(old?.targets?.inputPeer)} → {name(space.targets.inputPeer)}</bdi><br />
        {t('workspace_file_target')} · <bdi>{name(old?.targets?.filePeer)} → {name(space.targets.filePeer)}</bdi></p>
    {/each}
    <button disabled={busy || pending || reviewed.digest === digest} onclick={() => apply('restore')}>{t('backup_restore')}</button>
    <button disabled={busy || pending} onclick={() => reviewed = undefined}>{t('cancel')}</button>
  {/if}
</details>
<style>
 select { max-width:100% }
 p { overflow-wrap:anywhere }
 details { margin-block:10px; font-size:13px }
 summary { cursor:pointer; color:#cdb4ff }
 button { margin:4px 4px 0 0; white-space:normal; max-width:100% }
</style>
