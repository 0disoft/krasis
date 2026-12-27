<script>
  import Icon from './Icon.svelte';
  import { oppositeEdge } from './edge-overlap.js';
  let { t, snapshot, connectionNotice, placementNotice, openPlacement, updateNotice, openUpdates, inputDisplay, canRetryPermission, switchNotice, switchTarget, peerName, localPlatform, savedOverlap, shownEdge, addDevice } = $props();
  const verticalPlacement = $derived(shownEdge === 'TOP' || shownEdge === 'BOTTOM');
  const peerFirst = $derived(shownEdge === 'LEFT' || shownEdge === 'TOP');
  const firstPosition = $derived(verticalPlacement ? 'above' : 'left');
  const secondPosition = $derived(verticalPlacement ? 'below' : 'right');
  const indicatorIcons = { both: 'arrows-horizontal', left: 'arrow-left', right: 'arrow-right', waiting: 'wait' };
</script>

{#snippet deviceScreen(name, isLocal, side, alias)}
  <div class="screen" class:peer={!isLocal}
    class:approval={isLocal ? inputDisplay.permission === 'local' || canRetryPermission : ['peer','peer-expired'].includes(inputDisplay.permission)} title={alias || undefined}>
    <div class="display-panel" aria-hidden="true"></div>
    <div class="monitor-overlap" aria-hidden="true" class:confirmed={snapshot.state === 'CONNECTED'}>
      {#if savedOverlap}
        {@const range = isLocal ? savedOverlap.local : savedOverlap.remote}
        <span data-edge={isLocal ? shownEdge : oppositeEdge[shownEdge]}
          style:--band-start={range.start + '%'} style:--band-size={(range.end - range.start) + '%'}></span>
      {/if}
    </div>
    <div class="screen-content">
      <strong class="peer-name" dir="auto">{name}</strong>
      <span>{t(isLocal ? 'local' : 'peer')}{#if side} · {t(side)}{/if}</span>
    </div>
  </div>
{/snippet}

  <section class="canvas workspace-canvas" aria-label={t('devices')}>
    {#if connectionNotice}
      <div class="input-permission" class:connection-progress={!inputDisplay.permission && !canRetryPermission} role="status">
        <Icon name="info" size={19} />
        <span>{t(connectionNotice).replace('{device}', () => switchNotice ? switchTarget || t('switch_progress_selected_device') : inputDisplay.platform || peerName)}</span>
        {#if connectionNotice === updateNotice && !inputDisplay.permission && !canRetryPermission}
          <button class="notice-action" aria-haspopup="dialog" onclick={openUpdates}>{t('update_short')}</button>
        {:else if connectionNotice === placementNotice && snapshot.state === 'LOCAL'}
          <button class="notice-action" aria-haspopup="dialog" onclick={openPlacement}>{t('placement_settings')}</button>
        {/if}
      </div>
    {/if}
    {#if snapshot.state === 'LOCAL' && snapshot.peers.length === 0}
      <div class="empty-workspace"><Icon name="laptop" size={40} /><h2>{t('welcome_title')}</h2>
        <ol><li>{t('welcome_network')}</li><li>{t('welcome_pair')}</li><li>{t('welcome_move')}</li></ol>
        <button class="primary" aria-haspopup="dialog" onclick={addDevice}><Icon name="plus" size={18} />{t('welcome_start')}</button>
      </div>
    {:else}
    <div class="screens" class:connected={snapshot.state === 'CONNECTED'} class:vertical={verticalPlacement}>
      {#if peerFirst}
        {@render deviceScreen(inputDisplay.platform || peerName, false, firstPosition, peerName)}
      {:else}
        {@render deviceScreen(localPlatform, true, shownEdge && firstPosition, '')}
      {/if}
      {#if inputDisplay.indicator}
        <div class="input-indicator" class:active={['both', 'left', 'right', 'up', 'down'].includes(inputDisplay.indicator)} role="status">
          {#if inputDisplay.indicator === 'up' || inputDisplay.indicator === 'down' || (verticalPlacement && inputDisplay.indicator === 'both')}
            <span class="vertical-direction" aria-hidden="true">{inputDisplay.indicator === 'up' ? '↑' : inputDisplay.indicator === 'down' ? '↓' : '↕'}</span>
          {:else if indicatorIcons[inputDisplay.indicator]}<Icon name={indicatorIcons[inputDisplay.indicator]} size={27} />{/if}
          <span>{t('input_direction_' + inputDisplay.indicator)}</span>
        </div>
      {/if}
      {#if peerFirst}
        {@render deviceScreen(localPlatform, true, secondPosition, '')}
      {:else}
        {@render deviceScreen(inputDisplay.platform || peerName, false, shownEdge && secondPosition, peerName)}
      {/if}
    </div>
    {/if}
  </section>
<style>
  .workspace-canvas { padding:16px 24px; min-height:0; background:radial-gradient(ellipse at 50% 80%,#202039,transparent 70%), #101118; border:0; border-radius:14px; }
  .workspace-canvas::before { display:none; }
  .screens { min-height:0; gap:clamp(8px,1.6vw,22px); container-type:size; }
  .screens.vertical { flex-direction:column; gap:4px; }
  .screens.vertical .input-indicator { flex:0 0 auto; flex-direction:row; gap:8px; }
  .vertical-direction { font-size:22px; line-height:1; }
  .screen { width:min(40%,143cqh); max-width:430px; flex-shrink:1; container-type:inline-size; }
  .display-panel {
    position:absolute; inset:1% 0 17%; border-radius:clamp(5px,3cqw,14px);
    background:center / 100% 100% url('./assets/workspace-wave.svg');
    border:1px solid #888da6; box-shadow:inset 0 0 0 clamp(2px,1.2cqw,6px) #090a13, 0 16px 26px -12px #000b;
  }
  .screen:last-child .display-panel { transform:scaleX(-1); }
  .screen:not(.peer) .display-panel { filter:hue-rotate(-47deg); }
  .screens:not(.connected) .peer .display-panel { filter:grayscale(.88) brightness(.68); }
  .screen.approval .monitor-overlap { outline:2px solid #f4bd70; border-radius:clamp(5px,3cqw,14px); opacity:1; }
  .screen.approval .screen-content span { color:#ffe3b5; }
  .screen::before,.screen::after { content:""; position:absolute; left:50%; transform:translateX(-50%); }
  .screen::before { width:14%; bottom:4%; height:14%; background:linear-gradient(#141524,#6e7289 85%,#989cb3); clip-path:polygon(15% 0,85% 0,100% 100%,0 100%); }
  .screen::after { width:31%; height:2%; bottom:2%; background:linear-gradient(#acb0c6,#64687b); box-shadow:0 4px 10px #0009; border-radius:5px 5px 2px 2px; }
  .screen-content { gap:clamp(2px,2.2cqw,9px); inset:1% 6% 21%; text-align:center; text-shadow:0 1px 6px #18122799; }
  .screen.peer .screen-content strong { color:#fff; }
  .screens:not(.vertical) .input-indicator { position:relative; top:-9%; }
  .screens.vertical .display-panel { inset:1% 0; }
  .screens.vertical .screen::before,.screens.vertical .screen::after { display:none; }
  .screens.vertical .screen-content { inset:0 4%; }
  .screens.vertical .screen-content span { font-size:clamp(10px,6cqw,14px); }
  .screens.vertical .monitor-overlap { inset:2% 0; }
  .screens.vertical .screen { aspect-ratio:1.85; width:min(92%,calc(88cqh - 32px),360px); }
  @container (max-height:240px) {
    .screens.vertical .screen { aspect-ratio:2.7; width:min(92%,calc(128cqh - 48px)); }
    .screens.vertical .screen-content span { font-size:11px; }
    .screens.vertical .screen-content strong { font-size:15px; }
  }
  @container (max-width:155px) {
    .screen-content { gap:2px; }
    .screen-content span { line-height:1.1; }
  }
  .monitor-overlap { position:absolute; inset:1% 0 17%; pointer-events:none; opacity:.65; }
  .monitor-overlap.confirmed { opacity:1; }
  .monitor-overlap span { position:absolute; background:#bda2ff; border-radius:8px; box-shadow:0 0 6px #a77cff88; }
  .monitor-overlap [data-edge=LEFT], .monitor-overlap [data-edge=RIGHT] { top:var(--band-start); height:var(--band-size); width:4px; }
  .monitor-overlap [data-edge=TOP], .monitor-overlap [data-edge=BOTTOM] { left:var(--band-start); width:var(--band-size); height:4px; }
  .monitor-overlap [data-edge=LEFT] { left:0; }
  .monitor-overlap [data-edge=RIGHT] { right:0; }
  .monitor-overlap [data-edge=TOP] { top:0; }
  .monitor-overlap [data-edge=BOTTOM] { bottom:0; }
  .screen-content strong { font-size:clamp(14px,8.7cqw,36px); letter-spacing:-.035em; font-weight:600; }
  .screen-content span { font-size:clamp(10px,5cqw,14px); color:#e0def5; font-weight:500; }
  .input-permission { display:flex; align-items:center; gap:10px; margin:0; padding:12px 14px; background:#382e21; border-inline-start:3px solid #f4bd70; color:#ffe3b5; border-radius:7px; font-size:14px; line-height:1.55; }
  .connection-progress { background:transparent; border:0; padding:0; color:#d1d4e5; }
  .input-permission span { flex:1; text-wrap:pretty; }
  .notice-action { flex:none; background:#352c50; color:#e0d1ff; font-size:13px; padding:6px 13px; min-height:32px; }
  .input-permission :global(.icon) { flex-shrink:0; }
  .input-indicator { flex:0 0 90px; min-width:0; display:flex; flex-direction:column; align-items:center; justify-content:center; gap:5px; text-align:center; font-size:12px; color:var(--muted); overflow-wrap:anywhere; }
  .input-indicator.active { color:#dbcbff; font-weight:550; font-size:13px; }
  .input-indicator.active :global(.icon) { filter:brightness(0) saturate(100%) invert(70%) sepia(42%) saturate(624%) hue-rotate(213deg) brightness(107%); }
  .empty-workspace { display:flex; align-items:center; justify-content:center; flex-direction:column; gap:12px; min-height:200px; text-align:center; }
  .empty-workspace h2 { font-size:20px; margin:0; }
  .empty-workspace ol { margin:0; padding-left:20px; font-size:14px; line-height:1.8; text-align:left; max-width:440px; }
  .peer-name { max-width:100%; overflow:hidden; text-overflow:ellipsis; white-space:nowrap; }

  .workspace-canvas { gap:6px; overflow:auto; }
  .empty-workspace { margin:auto; }
  .input-permission { overflow-wrap:anywhere; }
  @media(max-height:560px),(max-width:820px) {
    .workspace-canvas { padding:8px 12px; }
    .input-permission { padding:6px 9px; font-size:13px; }
    .input-indicator { flex-basis:86px; }
    .input-indicator:lang(fr), .input-indicator:lang(es) { flex-basis:98px; }
    .empty-workspace { gap:6px; min-height:0; }
    .empty-workspace ol { font-size:13px; line-height:1.55; }
  }
</style>
