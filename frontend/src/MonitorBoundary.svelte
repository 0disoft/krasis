<script>
  import { onMount } from 'svelte';
  let { bridge, edge, disabled, t } = $props();
  let slot = $state('disabled');
  let busy = $state(false);
  let failed = $state(false);
  const choices = { LEFT:'left', RIGHT:'right', TOP:'above', BOTTOM:'below' };
  const opposite = { LEFT:'RIGHT', RIGHT:'LEFT', TOP:'BOTTOM', BOTTOM:'TOP' };

  onMount(async () => {
    try { slot = await bridge.load(edge); }
    catch { slot = 'unavailable'; }
  });

  async function save(event) {
    const field = event.currentTarget;
    const next = field.value;
    field.value = slot;
    if (disabled || busy || next === slot) return;
    busy = true;
    try {
      failed = !await bridge.save(edge, next);
      if (!failed) slot = next;
    } catch { failed = true; }
    finally { busy = false; }
  }
</script>
{#if slot !== 'disabled'}
  <div class="monitor-slot">
    {#if slot !== 'unavailable'}
      <label>{t('monitor_label')}
        <select value={slot} disabled={disabled || busy} onchange={save}>
          <option value="">{t('monitor_auto')}</option>
          {#each Object.entries(choices) as [position, key]}
            {#if position !== opposite[edge]}<option value={position}>{t(key)}</option>{/if}
          {/each}
        </select>
      </label>
      <p>{t('monitor_hint')}</p>
    {/if}
    {#if failed || slot === 'unavailable'}<p role="alert">{t('monitor_error')}</p>{/if}
  </div>
{/if}
<style>
  .monitor-slot { border-top:1px solid var(--line); padding-top:12px; margin-top:12px; }
  label { display:flex; align-items:center; flex-wrap:wrap; gap:8px; }
  select { max-width:100%; }
  p { font-size:.9em; color:var(--muted); margin:6px 0; }
  [role="alert"] { color:#ffb3ba; }
</style>
