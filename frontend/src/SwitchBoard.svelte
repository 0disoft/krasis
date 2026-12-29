<script>
  import { edges, manualRoutes } from './switch-layout.js';
  import { deviceName, workspaceTargets } from './workspace-profiles.js';
  let { peers, inspect, bindings, profiles, clipboard, switchTo, disabled, t } = $props();
  let layouts = $state.raw({});
  const ids = $derived(peers.map(p => p.fingerprint).join(','));
  const routes = $derived(manualRoutes(peers, layouts, bindings));
  const filePeer = $derived(workspaceTargets(profiles)?.filePeer);
  export function applyPlacement(id, layout) {
    layouts = {...layouts, [id]: layout};
  }
  $effect(() => {
    if (!ids) return;
    let current = true;
    const targets = ids.split(',');
    layouts = {};
    // Bound simultaneous IPC even when a directory contains many saved peers.
    async function read() {
      const next = {};
      for (const id of targets) {
        try { next[id] = await inspect(id); }
        catch { next[id] = {code:'unavailable'}; }
        if (!current) return;
      }
      // Keep placements saved while this initial read was in flight.
      layouts = {...next, ...layouts};
    }
    void read();
    return () => { current = false; };
  });
</script>
<section aria-label={t('switch_board')}>
    <p>{t('switch_board_hint')}</p>
    <div class="map">
      <strong>{t('local')}</strong>
      {#each Object.keys(edges) as edge}
        <div class={edge}>
          {#each routes.filter(r => r.edge === edge) as route (route.peer.fingerprint)}
            {@const peer = route.peer}
            <button type="button" disabled={disabled || !route.selectable}
              class:current={peer.inputConnected} onclick={() => switchTo(peer)}>
              <bdi>{deviceName(peer,profiles)}</bdi>
              <small>{t(peer.inputConnected ? 'device_input_connected' : peer.online ? 'device_online' : 'ws_offline')}</small>
              {#if route.key}<small>Ctrl + Alt + {route.key}</small>{/if}
              {#if clipboard?.peer === peer.fingerprint}<small>{t('clipboard')}</small>{/if}
              {#if filePeer === peer.fingerprint}<small>{t('workspace_file_target')}</small>{/if}
            </button>
          {/each}
        </div>
      {/each}
    </div>
    {#each routes.filter(r => !r.edge) as route}
      <p><bdi>{route.peer.alias}</bdi> · {t('input_switch_target_unavailable')}</p>
    {/each}
</section>
<style>
  section { border-bottom:1px solid var(--line); padding-bottom:12px; margin-bottom:12px; }
  p { font-size:13px; margin-bottom:10px; }
  strong { color:#e3d7ff; }
  .map {display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:6px;align-items:center;text-align:center}
  strong {grid-area:2/2}
  .TOP {grid-area:1/2} .LEFT {grid-area:2/1} .RIGHT {grid-area:2/3} .BOTTOM {grid-area:3/2}
  button {display:block;width:100%;margin:4px 0;padding:8px;overflow-wrap:anywhere;white-space:normal}
  small {display:block;color:var(--muted)}
  button.current {opacity:1;background:#1a3936;color:#94edcc}
</style>
