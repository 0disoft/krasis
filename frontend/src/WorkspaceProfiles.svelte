<script>
  import { workspaceModes, workspaceTargets } from './workspace-profiles.js';

  let { profiles, peers, change, busy, status, t } = $props();
  let inputPeer = $state('');
  let filePeer = $state('');

  const targets = $derived(workspaceTargets(profiles));
  $effect(() => {
    inputPeer = targets?.inputPeer ?? '';
    filePeer = targets?.filePeer ?? '';
  });

  function save(event) {
    event.preventDefault();
    void change('targets', profiles.active, inputPeer, filePeer);
  }
</script>

<section aria-labelledby="workspace-profile-title">
  <h3 id="workspace-profile-title">{t('workspace_profile')}</h3>
  {#if profiles}
    <label>{t('workspace_profile_active')}
      <select value={profiles.active} disabled={busy} onchange={event => {
        const mode = event.currentTarget.value;
        event.currentTarget.value = profiles.active;
        void change('select', mode);
      }}>
        {#each workspaceModes as [mode, key] (mode)}<option value={mode}>{t(key)}</option>{/each}
      </select>
    </label>
    {#if targets}
      <form onsubmit={save}>
        <label>{t('workspace_input_target')}
          <select bind:value={inputPeer} disabled={busy}>
            <option value="">{t('workspace_no_default')}</option>
            {#if inputPeer && !peers.some(peer => peer.fingerprint === inputPeer)}
              <option value={inputPeer}>{t('workspace_unavailable_peer')}</option>
            {/if}
            {#each peers as peer (peer.fingerprint)}<option value={peer.fingerprint}>{peer.alias}</option>{/each}
          </select>
        </label>
        <label>{t('workspace_file_target')}
          <select bind:value={filePeer} disabled={busy}>
            <option value="">{t('workspace_no_default')}</option>
            {#if filePeer && !peers.some(peer => peer.fingerprint === filePeer)}
              <option value={filePeer}>{t('workspace_unavailable_peer')}</option>
            {/if}
            {#each peers as peer (peer.fingerprint)}<option value={peer.fingerprint}>{peer.alias}</option>{/each}
          </select>
        </label>
        <button class="primary" disabled={busy || (inputPeer === targets.inputPeer && filePeer === targets.filePeer)}>{t('device_group_save')}</button>
      </form>
    {/if}
  {/if}
  {#if status}<p role="status">{t('workspace_profile_' + status)}</p>{/if}
</section>

<style>
  section { margin: 0 0 14px; padding: 10px; border: 1px solid #454a55; border-radius: 8px; }
  h3 { margin: 0 0 6px; font-size: 14px; }
  label { display: inline-flex; gap: 6px; align-items: center; flex-wrap: wrap; }
  form { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; margin-top: 8px; }
  select { max-width: 230px; }
  p { margin: 7px 0 0; }
</style>
