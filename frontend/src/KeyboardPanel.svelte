<script>
  import { getContext } from 'svelte';
  import { statusContext } from './status-hub.js';
  const statuses = getContext(statusContext);
  import { nativeText } from './native-i18n.js';
  import { onMount, untrack } from 'svelte';
  import { createKeyboardBridge, emptyKeyboard, keyboardMatchBlock } from './keyboard-bridge.js';
  let { peer = '', locale = 'ko', active = false } = $props();
  let value = $state(emptyKeyboard(''));
  let busy = $state(false);
  let notice = $state('');
  let bridge = $state.raw();
  let refreshing = $state(false);
  let disposed = false;
  const t = key => nativeText(locale, key);
  const local = $derived(value.local);
  const remote = $derived(value.peer === peer ? value.remote : {caps:'UNKNOWN',num:'UNKNOWN',hangul:'UNKNOWN'});
  const keys = ['caps','num','hangul'];
  const mismatch = key => key !== 'hangul' && local[key] !== 'UNKNOWN' && remote[key] !== 'UNKNOWN' && local[key] !== remote[key];
  const block = $derived(refreshing ? 'waiting' : keyboardMatchBlock(value, peer, busy));
  const canMatch = $derived(block === '');
  async function match() {
    if (!bridge || !canMatch) return;
    const target = peer;
    busy = true;
    const next = await bridge.match(target);
    if (!disposed && target === peer) {
      value = next;
      notice = next.code === 'sent' ? 'kbd_success' : 'kbd_failure';
    }
    busy = false;
  }
  $effect(() => {
    const target = peer, enabled = active && !!bridge;
    value = emptyKeyboard(target);
    notice = '';
    if (!enabled) return;
    let cancelled = false;
    async function poll() {
      if (disposed || cancelled) return;
      if (!busy && !refreshing) {
        refreshing = true;
        try {
          const next = await bridge.refresh(target);
          if (!disposed && !cancelled && target === peer) value = next;
        } finally { if (!disposed) refreshing = false; }
      }
    }
    const unsubscribe = untrack(() => statuses.subscribe('keyboard:'+target, {interval:()=>2000, read:poll}));
    return () => { cancelled = true; unsubscribe(); };
  });
  onMount(() => {
    void (async () => {
      try {
        const { Call } = await import(/* @vite-ignore */ '/wails/runtime.js');
        const name = 'github.com/0disoft/krasis/internal/workspacehost.WorkspaceService.';
        bridge = createKeyboardBridge({KeyboardRefresh:peer=>Call.ByName(name+'KeyboardRefresh',peer),KeyboardMatch:peer=>Call.ByName(name+'KeyboardMatch',peer)});
      } catch { if (!disposed) value = emptyKeyboard(peer); }
    })();
    return () => { disposed = true; };
  });
</script>
<div class="keyboard-panel">
  <h3 id="keyboard-state">{t('kbd_state')}</h3>
  <table aria-labelledby="keyboard-state">
    <thead><tr><th></th><th scope="col">Caps Lock</th><th scope="col">Num Lock</th><th scope="col">{t('kbd_ime')}</th></tr></thead>
    <tbody>
      {#each [local,remote] as row,i}
        <tr>
          <th scope="row">{t(i ? 'kbd_remote' : 'kbd_local')}</th>
          {#each keys as key}
            <td class:different={mismatch(key)}>{t('kbd_' + row[key])}</td>
          {/each}
        </tr>
      {/each}
    </tbody>
  </table>
  <p id="keyboard-match-help">{block ? t('kbd_' + block) : (t('kbd_help'))}</p>
  <p>{t('kbd_exclude')}</p>
  <button disabled={!canMatch} aria-describedby="keyboard-match-help" onclick={match}>{t('kbd_match')}</button>
  {#if notice}<p role="status">{t(notice)}</p>{/if}
</div>
<style>
  h3 { margin:0; font-size:14px; }
  table { width:100%; table-layout:fixed; margin:8px 0 12px; border-collapse:collapse; font-size:13px; }
  th,td { padding:7px 2px; border-bottom:1px solid var(--line); text-align:center; overflow-wrap:anywhere; }
  th { color:var(--muted); font-weight:500; }
  th[scope=row] { text-align:start; }
  .different { font-weight:700; color:#ffcf92; background:#392f29; }
  p { margin:6px 0; font-size:13px; }
  button { margin-top:6px; width:100%; }
</style>
