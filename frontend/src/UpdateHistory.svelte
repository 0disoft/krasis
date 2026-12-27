<script>
  import { onDestroy } from 'svelte';
  import { nativeText } from './native-i18n.js';
  import { workspaceUpdateNotice } from './update-progress.js';

  let { overview, selectedName, locale, ubuntu, clipboardAccess, progress } = $props();
  let open = $state(false);
  let rows = $state.raw([]);
  let status = $state('');
  let revision = 0;
  const t = key => nativeText(locale, key);
  const label = code => t(!code || code === 'UNKNOWN' ? 'overview_UNKNOWN' : 'history_' + code);
  const version = n => n ? 'g' + n : '—';
  const date = ms => new Date(ms).toLocaleString(locale);
  const result = code => {
    const key = workspaceUpdateNotice({updatePhase: code});
    return key ? t(key).replace('{device}', () => t('peer')) : label(code);
  };

  async function load() {
    const request = ++revision;
    status = 'loading';
    try {
      const { Call } = await import(/* @vite-ignore */ '/wails/runtime.js');
      const data = await Call.ByName('github.com/0disoft/krasis/internal/workspacehost.WorkspaceService.UpdateHistory');
      if (request !== revision) return;
      if (!Array.isArray(data)) throw new Error();
      rows = data.slice(0, 20);
      status = 'ready';
    } catch {
      if (request === revision) status = 'failed';
    }
  }
  $effect(() => {
    // Read only while expanded and when the existing update notice changes.
    void progress;
    if (open) void load();
  });
  onDestroy(() => { revision++; });
</script>

<details bind:open>
  <summary>{t('history_title')}</summary>
  {#if open}
    {#if selectedName}
      <p>{selectedName} · {t(overview.complete ? 'proof_done' : 'proof_pending')}</p>
    {/if}
    {#if ubuntu}
      <p>{t('history_live')} · {clipboardAccess === 'OFF' ? label('OFF') : t('clipboard_access_' + (clipboardAccess || 'UNKNOWN'))}</p>
    {/if}
    {#if status === 'failed'}
      <p role="alert">{t('unavailable')}</p>
    {:else if status === 'ready' && !rows.length}
      <p>{t('history_empty')}</p>
    {:else}
      {#each rows as row}
        <article>
          <strong>{version(row.from)} → {version(row.to)}</strong>
          <time>{date(row.started)}</time>
          <p class:success={row.result === 'RECONNECTED'}>{result(row.result)}</p>
          <dl>
            <dt>{t('history_check')}</dt><dd>{label(row.check)}</dd>
            <dt>{t('history_install')}</dt><dd>{label(row.install)}</dd>
            {#if row.restarted}
              <dt>{t('history_restart')}</dt><dd>{date(row.restarted)}</dd>
            {/if}
            {#if ubuntu}
              <dt>{t('history_capture')}</dt><dd>{label(row.capture)}</dd>
              <dt>{t('inbound_control')}</dt><dd>{label(row.receiver)}</dd>
            {/if}
            {#if row.finished}
              <dt>{t('history_finish')}</dt><dd>{date(row.finished)}</dd>
              {#if row.result === 'RECONNECTED' && row.restarted && row.finished >= row.restarted}
                <dt>{t('history_elapsed')}</dt><dd>{(row.finished-row.restarted).toLocaleString(locale)} ms</dd>
              {/if}
            {/if}
          </dl>
        </article>
      {/each}
    {/if}
    <button disabled={status === 'loading'} onclick={load}>{t('upd_refresh')}</button>
  {/if}
</details>

<style>
  details { margin-top:16px; border-top:1px solid var(--line); padding-top:14px; font-size:14px; }
  summary { cursor:pointer; font-weight:600; }
  article { margin:12px 0; padding:12px; border:1px solid var(--line); border-radius:10px; background:#1c1f26; overflow-wrap:anywhere; }
  time { display:block; font-size:12px; color:var(--muted); margin-top:4px; }
  .success { color:#72e2b7; }
  dl { display:grid; grid-template-columns: minmax(0, 2fr) minmax(0, 3fr); gap:6px 12px; margin:0; font-size:13px; }
  dt { color:var(--muted); }
  dd { margin:0; text-align:end; }
</style>
