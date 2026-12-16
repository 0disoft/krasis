<script>
  import { workspaceName } from './workspace-profiles.js';
  let { digest, preview, change, busy, t, peers } = $props();
  let pending = $state(false), reviewed = $state.raw(), failed = $state(false);
  async function check() {
    if (pending || busy) return;
    pending = true;
    failed = false;
    reviewed = undefined;
    try {
      const v = await preview();
      if (v?.code !== 'ok' || !v.profiles?.spaces || !/^[a-f0-9]{64}$/.test(v.digest)) throw new Error();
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
    <p>{t('workspace_profile_active')} · <bdi>{workspaceName(reviewed.profiles,reviewed.profiles.active,t)}</bdi></p>
    {#each Object.entries(reviewed.profiles.spaces) as [id,space]}
      <p><bdi>{workspaceName(reviewed.profiles,id,t)}</bdi> · {Object.keys(space.members).length}<br />
        {t('workspace_input_target')} · <bdi>{name(space.targets.inputPeer)}</bdi><br />
        {t('workspace_file_target')} · <bdi>{name(space.targets.filePeer)}</bdi></p>
    {/each}
    <button disabled={busy || pending || reviewed.digest === digest} onclick={() => apply('restore')}>{t('backup_restore')}</button>
    <button disabled={busy || pending} onclick={() => reviewed = undefined}>{t('cancel')}</button>
  {/if}
</details>
<style>
 details { margin-block:10px; font-size:13px }
 summary { cursor:pointer; color:#cdb4ff }
 button { margin:4px 4px 0 0; white-space:normal; max-width:100% }
</style>
