<script>
  import { getContext } from 'svelte';
  import { statusContext } from './status-hub.js';
  import { steps, arrow } from './input-check.js';
  let { t, recoveryNames, connected } = $props();
  const hub = getContext(statusContext);
  let open = $state(false), report = $state.raw(), baseline = $state(), observed = $state({});
  const stages = ['boundary','exchange','capture','entry','first','dispatch'];
  const ms = us => (us/1000).toFixed(3);
  function clearReport() {
    report = undefined;
  }
  function reset() {
    observed = {};
    baseline = undefined;
    clearReport();
  }
  function restart() {
    reset();
    hub.invalidate('handoff-stages');
  }
  $effect(() => {
    reset();
    if (!open || !recoveryNames) return;
    const active = connected;
    return hub.subscribe('handoff-stages', {
      interval: () => active ? 1500 : 5000,
      read: () => recoveryNames.stages(),
      apply(value) {
        if (!Number.isSafeInteger(value?.applied)) { clearReport(); return; }
        if (baseline === undefined || value.applied < baseline) {
          baseline = value.applied;
        }
        report = value;
      },
      failed: clearReport,
    });
  });
  function wheelPad(node) {
    function scroll(event) {
      if (event.ctrlKey || !event.deltaY) return;
      event.preventDefault();
      observed.wheel = true;
    }
    node.addEventListener('wheel', scroll, {passive:false});
    return {destroy: () => node.removeEventListener('wheel', scroll)};
  }
  function key(event) { observed = arrow(observed,event); }
</script>

<button class="inspect" aria-expanded={open} onclick={() => open = !open}>{t('ic_title')}</button>
{#if open}
  {#if connected}
    <p>{t('ic_help')}</p>
    <button class="pad" onpointermove={() => observed.move = true}
      onclick={e => { if (e.detail > 0) { e.currentTarget.focus(); observed.click = true; } }}
      use:wheelPad
      onkeydown={key} onkeyup={key}
      onblur={() => { if (observed.held) observed = {...observed, held:false, repeat:false}; }}>
      {#each steps as step}
        <span class:done={observed[step]}>{observed[step] ? '✓' : '○'} {t('ic_'+step)}</span>
      {/each}
    </button>
    <p>{t('ic_count')} {report ? report.applied - baseline : t('ws_unknown')}</p>
    <button onclick={restart}>{t('ic_reset')}</button>
  {:else}
    <p>{t('ic_connect')}</p>
  {/if}
  <p>{t('ic_info')}</p>
  <div class="metrics">
    <table>
      <thead><tr><th>ms</th><th>n</th><th>{t('ic_mean')}</th><th>P95</th><th>Max</th></tr></thead>
      <tbody>
        {#each stages as stage}
          {@const row = report?.[stage]}
          <tr><th scope="row">{t('ic_'+stage)}</th>
            {#if row?.count}
              <td>{row.count}</td><td>{ms(row.meanMicros)}</td><td>{ms(row.p95Micros)}</td><td>{ms(row.maxMicros)}</td>
            {:else}<td colspan="4">{t('ws_unknown')}</td>{/if}
          </tr>
        {/each}
      </tbody>
    </table>
  </div>
{/if}
<style>
  .inspect { margin-block:12px 4px; color:#e2d7ff; background:#403462; }
  .inspect[aria-expanded=true]:not(:hover) { background:#ece6ff; color:#1c1930; }
  .pad { background:radial-gradient(#9893d04f 1px,transparent 1px) 0 0/16px 16px,#171925; }
  .pad span { background:#21242e; padding:6px; border-radius:5px; }
  .pad { width:100%; display:flex; flex-wrap:wrap; justify-content:center; gap:.8rem; min-height:9rem; height:auto; }
  .done { color:#78e8b5; }
  .metrics { overflow:auto; }
  table { width:100%; font-size:.88rem; font-variant-numeric:tabular-nums; text-align:right; }
  th:first-child { text-align:left; }
  td,th { padding:.25rem; }
</style>
