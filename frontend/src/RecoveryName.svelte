<script>
  import { onMount } from 'svelte';
  let { bridge, fp, t } = $props();
  let host = $state(''), original = $state(''), status = $state(''), busy = $state(false);
  onMount(() => {
    let active = true;
    bridge.load(fp).then(v => {
      if (active && v?.code === 'ok' && typeof v.host === 'string') {
        host = original = v.host;
        status = 'ready';
      } else if (active && v?.code === 'listener') status = 'listener';
    }).catch(() => {});
    return () => { active = false; };
  });
  async function save(event) {
    event.preventDefault();
    if (busy || original === host) return;
    busy = true;
    try {
      const v = await bridge.save(fp,host);
      if (v?.code !== 'ok' || typeof v.host !== 'string') throw new Error();
      original = host = v.host;
      status = 'saved';
    } catch { status = 'failed'; }
    finally { busy = false; }
  }
</script>
{#if status === 'listener'}
  <p>{t('recovery_listener')}</p>
{:else if status}
  <form onsubmit={save}>
    <label>{t('recovery_name')}
      <input bind:value={host} placeholder="laptop.local" maxlength="69" autocapitalize="off"
        autocomplete="off" spellcheck="false" disabled={busy} oninput={() => status='ready'} />
    </label>
    <button disabled={busy || host === original}>{t('shelf_save')}</button>
    <small>{t('recovery_help')}</small>
    <span role="status">{status === 'failed' ? t('recovery_error') : status === 'saved' ? t('recovery_saved') : ''}</span>
  </form>
{/if}
<style>
 form { display:flex; flex-wrap:wrap; gap:8px; align-items:end; margin-block:10px }
 label { display:grid; flex:1; min-width:min(180px,100%); gap:5px }
 input { width:100%; min-width:0; box-sizing:border-box; padding:8px; color:inherit; background:var(--bg); border:1px solid var(--line); border-radius:6px; font:inherit }
 small,span { flex-basis:100% }
</style>
