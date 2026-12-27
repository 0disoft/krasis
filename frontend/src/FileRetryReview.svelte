<script>
  import { retryGroups, selectedRetries } from './file-retry.js';
  let { queue, peers, run, disabled, size, t } = $props();
  let selected = $state([]);
  let submitting = $state(false);
  let skipped = $state.raw({});
  const groups = $derived(retryGroups(queue, peers));
  const targets = $derived(selectedRetries(groups, selected));
  const reasons = new Set(['stale_offer','peer_unavailable','invalid_file','large_required','file_too_large']);
  async function retry(event) {
    if (event.detail > 1 || disabled || submitting || !targets.length) return;
    submitting = true;
    try {
      const result = await run('retrySelected', targets);
      if (result?.skipped) skipped = result.skipped;
      if (result?.code === 'ok') selected = [];
    } finally { submitting = false; }
  }
</script>

{#if groups.length}
  <section aria-label={t('retry_review')}>
    <h4>{t('retry_review')}</h4>
    <p>{t('retry_help')}</p>
    {#each groups as group (group.peer)}
      <fieldset disabled={disabled || submitting || !group.eligible}>
        <legend><bdi>{group.alias || t('device_previous_sender')}</bdi> · {group.peer.slice(0,8)}</legend>
        {#if !group.eligible}<p>{t(group.alias ? 'device_file_error_peer_unavailable' : 'retry_removed')}</p>{/if}
        {#each group.items as item (item.key)}
          {@const reason = skipped[item.target.id]}
          <label>
            <input type="checkbox" disabled={item.ambiguous} bind:group={selected} value={item.key} />
            <span><bdi>{item.name}</bdi> · {t('device_file_'+item.state)}
              {#if item.ambiguous}<small>{t('retry_duplicate')}</small>
              {:else if reason === 'source_changed'}<small>{t('retry_mismatch')}</small>
              {:else if reasons.has(reason)}<small>{t('device_file_error_'+reason)}</small>{/if}
            </span>
            {#if item.bytes || !item.code}<span>{size(item.bytes)}</span>{/if}
          </label>
        {/each}
      </fieldset>
    {/each}
    <button class="primary" disabled={disabled || submitting || !targets.length} onclick={retry}>
      {t('retry_selected').replace('{count}',String(targets.length))}
    </button>
  </section>
{/if}
<style>
  section { margin-block:12px; padding-block:12px; border-block:1px solid var(--line); }
  h4, p { margin:0 0 6px; }
  p, legend, small { font-size:13px; line-height:1.5; color:var(--muted); }
  fieldset { border:0; padding:0; min-width:0; margin:12px 0; }
  legend { padding:0; overflow-wrap:anywhere; }
  label { display:grid; grid-template-columns:auto minmax(0,1fr) auto; align-items:center; gap:8px; padding-block:5px; overflow-wrap:anywhere; }
  small { display:block; color:#ffc690; }
</style>
