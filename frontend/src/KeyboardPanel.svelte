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
  let expanded = $state(false);
  let refreshing = $state(false);
  let disposed = false;
  const t = key => nativeText(locale, key);
  const local = $derived(value.local);
  const remote = $derived(value.peer === peer ? value.remote : {caps:'UNKNOWN',num:'UNKNOWN',hangul:'UNKNOWN'});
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
    const target = peer, enabled = active && expanded && !!bridge;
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
<details class="keyboard-panel" ontoggle={e => expanded = e.currentTarget.open}>
  <summary>{t('kbd_state')}</summary>
  <table>
    <thead><tr><th></th><th>Caps Lock</th><th>Num Lock</th><th>{t('kbd_ime')}</th></tr></thead>
    <tbody>
      <tr><th>{t('kbd_local')}</th>{#each ['caps','num','hangul'] as key}<td>{t('kbd_' + local[key])}</td>{/each}</tr>
      <tr><th>{t('kbd_remote')}</th>{#each ['caps','num','hangul'] as key}<td>{t('kbd_' + remote[key])}</td>{/each}</tr>
    </tbody>
  </table>
  <p id="keyboard-match-help">{block ? t('kbd_' + block) : (t('kbd_help'))}</p>
  <p>{t('kbd_exclude')}</p>
  <button disabled={!canMatch} aria-describedby="keyboard-match-help" onclick={match}>{t('kbd_match')}</button>
  {#if notice}<p role="status">{t(notice)}</p>{/if}
</details>
<style>
  .keyboard-panel{margin:16px 0;font-size:14px;color:var(--muted,#aaa)}
  summary{cursor:pointer}table{margin:12px 0;border-collapse:collapse}th,td{padding:6px 16px;text-align:left}p{margin:8px 0}
</style>
