<script>
  let { overview, locale, current, selectedName, t } = $props();
  const clock = $derived(new Intl.DateTimeFormat(locale, { timeStyle:'medium' }));
  const columns = $derived([
    { name:t('local'), workspace:current.localWorkspace, app:current.appGeneration, ...overview.local },
    { name:selectedName || t('peer'), workspace:current.peerWorkspace, app:overview.peer.report?.app, ...overview.peer }
  ]);
  const version = n => n ? 'g'+n : '—';
</script>
<table aria-label={t('upd_title')}>
  <thead><tr><td></td>{#each columns as col}<th scope="col" title={col.name}>{col.name}</th>{/each}</tr></thead>
  <tbody>
    <tr><th scope="row">{t('overview_status')}</th>{#each columns as col}
      {@const state = col.state}
      <td class:attention={['INPUT','FILES','PEER','WAITING','APPROVAL','PERMISSION','UNCONFIRMED','MISMATCH'].includes(state)} class:verified={state==='CURRENT'||state==='RECONNECTED'}><span role="status">{t('overview_'+state)}</span></td>
    {/each}</tr>
    {#if current.peer && columns.some(col => col.action || col.permission)}
      <tr>
        <th scope="row">{t('proof_next')}</th>
        {#each columns as col}
          <td>
            {#if col.permission}
              {@const expired = col.permission === 'expired'}
              {#if col === columns[1]}
                {t(expired ? 'input_permission_peer_retry_help' : 'input_permission_peer').replace('{device}', () => col.name)}
              {:else}
                {t(expired ? 'input_permission_retry_help' : 'input_permission_local')}
              {/if}
            {:else if col.action}
              {#if col === columns[1] && selectedName}<strong>{selectedName}</strong><br />{/if}
              {t('proof_'+col.action)}
            {:else}—{/if}
          </td>
        {/each}
      </tr>
    {/if}
    <tr><th scope="row">{t('overview_installed')}</th>{#each columns as col}<td>{version(col.report?.installed)}</td>{/each}</tr>
    <tr><th scope="row">{t('overview_candidate')}</th>{#each columns as col}<td class:newer={col.report?.installed > 0 && col.report.candidate > col.report.installed}>{version(col.report?.candidate)}</td>{/each}</tr>
    <tr><th scope="row">{t('upd_app_version')}</th>{#each columns as col}<td>{version(col.app)}</td>{/each}</tr>
    <tr><th scope="row">{t('overview_agent')}</th>{#each columns as col}<td>{version(col.agent)}</td>{/each}</tr>
    <tr class="route"><th scope="row">{t('overview_route')}</th>{#each columns as col}<td>{col.report ? t('overview_'+col.report.channel) : col===columns[1] && current.peerUpdateChannel==='APT' ? 'Ubuntu APT' : '—'}</td>{/each}</tr>
    {#if columns.some(col => col.at)}
    <tr><th scope="row">{t('proof_at')}</th>{#each columns as col}<td>{col.at ? clock.format(col.at) : '—'}</td>{/each}</tr>
    {/if}
    {#if columns.some(col => col.workspace)}
    {#each ['mode','ring'] as field}
      <tr><th scope="row">{t(field === 'mode' ? 'rollout_mode' : 'rollout_support')}</th>
        {#each columns as col}<td>{col.workspace ? t('rollout_'+col.workspace[field]) : '—'}</td>{/each}
      </tr>
    {/each}
    {/if}
  </tbody>
</table>
{#if current.peer}
  <p class="result" class:done={overview.complete} role="status">{t(overview.complete ? 'proof_done' : 'proof_pending')}</p>
{/if}
<p class="hint">{t('overview_hint')}</p>
<style>
  .result { margin:8px 0; font-size:13px; color:var(--muted); }
  .done { color:#72e2b7; }
  table { width:100%; table-layout:fixed; border-collapse:collapse; font-size:13px; line-height:1.45; text-align:center; font-variant-numeric:tabular-nums; }
  th,td { padding:5px 7px; border-bottom:1px solid var(--line); overflow-wrap:anywhere; }
  th:first-child,thead td { width:23%; }
  thead th { color:#f1edff; font-size:14px; line-height:1.5; }
  td.newer { color:#e3d5ff; font-weight:650; background:#302941; }
  tbody tr:first-child > * { padding-block:10px; }
  tbody tr:first-child td { text-wrap:balance; }
  tbody tr:has(.newer) th { color:#e0d2ff; }
  .route > * { border-bottom-color:#57586b; }
  .route ~ tr { color:#c2c6d6; }
  tbody th { font-weight:500; color:var(--muted); text-align:left; padding-left:4px; }
  thead { position:sticky; top:-14px; z-index:1; background:#191b23; }
  @media(min-height:700px) { th,td { padding-block:8px; } }
  tbody tr:first-child td { font-size:14px; font-weight:600; color:#d6c2ff; }
  tbody tr:first-child td.attention { color:#ffd096; }
  tbody tr:first-child td.verified { color:#72e2b7; }
  .hint { font-size:12px; color:var(--muted); margin:8px 0; }
</style>
