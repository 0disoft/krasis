<script>
  import { updateState } from './update-overview.js';
  let { current, selectedName, t } = $props();
  const columns = $derived([
    { name:t('local'), workspace:current.localWorkspace, app:current.appGeneration, agent:current.localGeneration, report:current.localDesktop, hold:current.hold },
    { name:selectedName || t('peer'), workspace:current.peerWorkspace, app:current.peerDesktop?.app, agent:current.peerGeneration, report:current.peerDesktop }
  ]);
  const version = n => n ? 'g'+n : '—';
</script>
<table aria-label={t('upd_title')}>
  <thead><tr><td></td>{#each columns as col}<th scope="col" title={col.name}>{col.name}</th>{/each}</tr></thead>
  <tbody>
    <tr><th scope="row">{t('overview_installed')}</th>{#each columns as col}<td>{version(col.report?.installed)}</td>{/each}</tr>
    <tr><th scope="row">{t('upd_app_version')}</th>{#each columns as col}<td>{version(col.app)}</td>{/each}</tr>
    <tr><th scope="row">{t('overview_agent')}</th>{#each columns as col}<td>{version(col.agent)}</td>{/each}</tr>
    {#each ['mode','ring'] as field}
      <tr><th scope="row">{t(field === 'mode' ? 'rollout_mode' : 'rollout_support')}</th>
        {#each columns as col}<td>{col.workspace ? t('rollout_'+col.workspace[field]) : '—'}</td>{/each}
      </tr>
    {/each}
    <tr><th scope="row">{t('overview_candidate')}</th>{#each columns as col}<td>{version(col.report?.candidate)}</td>{/each}</tr>
    <tr><th scope="row">{t('overview_route')}</th>{#each columns as col}<td>{col.report ? t('overview_'+col.report.channel) : col===columns[1] && current.peerUpdateChannel==='APT' ? 'Ubuntu APT' : '—'}</td>{/each}</tr>
    <tr><th scope="row">{t('overview_status')}</th>{#each columns as col}
      {@const state = updateState(col.report,col.agent,col.hold)}
      <td class:verified={state==='CURRENT'||state==='RECONNECTED'}><span role="status">{t('overview_'+state)}</span></td>
    {/each}</tr>
  </tbody>
</table>
<p class="hint">{t('overview_hint')}</p>
<style>
  table { width:100%; table-layout:fixed; border-collapse:collapse; font-size:13px; text-align:center; background:#1c1f26; }
  th,td { padding:6px 5px; border-bottom:1px solid var(--line); overflow-wrap:anywhere; }
  th:first-child,thead td { width:29%; }
  thead th { white-space:nowrap; text-overflow:ellipsis; overflow:hidden; color:#d6c2ff; }
  tbody th { font-weight:500; color:var(--muted); text-align:left; padding-left:10px; }
  .verified { color:#72e2b7; }
  .hint { font-size:12px; color:var(--muted); margin:8px 0; }
</style>
