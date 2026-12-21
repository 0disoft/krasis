<script>
  import { boundaryPoint, oppositeEdge } from './edge-overlap.js';
  let { edge, draft, screen, change, t } = $props();
  let progress = $state(50);
  const stacked = $derived(edge === 'TOP' || edge === 'BOTTOM');
  const reversed = $derived(edge === 'LEFT' || edge === 'TOP');
  function drag(event, side, key) {
    const handle = event.currentTarget;
    if (!handle.hasPointerCapture(event.pointerId)) return;
    const track = handle.parentElement.getBoundingClientRect();
    const percent = stacked ? (event.clientX-track.left)/track.width : (event.clientY-track.top)/track.height;
    change(side,key,Math.round(percent*100));
  }
</script>

<div class="tiles" class:stacked class:reversed>
  {#each ['local','remote'] as side}
    {@const local = side === 'local'}
    {@const span = draft[side]}
    {@const point = boundaryPoint(span,progress,local ? (stacked ? screen?.width : screen?.height) : undefined)}
    <div class="tile">
      <strong>{t(local ? 'local' : 'peer')}</strong>
      {#if local && screen?.review}
        <small>{screen.width}×{screen.height} · {screen.scale/10}% · {screen.rotation}°</small>
      {/if}
      {#if point}
        <output>{Number(point.percent.toFixed(2))}%{point.position != null ? ' · '+point.position : ''}</output>
      {/if}
      <div class="track {local ? edge : oppositeEdge[edge]}">
        <div class="band" style:--from={span.start+'%'} style:--size={span.end-span.start+'%'}></div>
        {#each ['start','end'] as key}
          <button type="button" role="slider" aria-label={t(local?'local':'peer')+' '+t('overlap_'+key)}
            aria-orientation={stacked?'horizontal':'vertical'} aria-valuenow={span[key]}
            aria-valuemin={key==='start'?2:span.start+5} aria-valuemax={key==='end'?98:span.end-5}
            style:--pos={span[key]+'%'} onpointerdown={e=>e.currentTarget.setPointerCapture(e.pointerId)}
            onpointermove={e=>drag(e,side,key)} onkeydown={e=>{
              const step = {ArrowLeft:-1,ArrowUp:-1,ArrowRight:1,ArrowDown:1,Home:-100,End:100}[e.key];
              if (step) { e.preventDefault(); change(side,key,span[key]+step); }
            }}></button>
        {/each}
        {#if point}<i style:--pos={point.percent+'%'}></i>{/if}
      </div>
    </div>
  {/each}
</div>
<label>{t('route_preview')} <input type="range" min="0" max="100" bind:value={progress} /></label>

<style>
  .tiles { display:flex; gap:28px; margin:15px 10px; }
  .reversed { flex-direction:row-reverse; }
  .stacked { flex-direction:column; }
  .stacked.reversed { flex-direction:column-reverse; }
  .tile { flex:1; min-height:145px; position:relative; display:grid; align-content:center; justify-items:center; gap:4px; background:#171922; border:1px solid #686f82; border-radius:6px; font-size:13px; }
  .stacked .tile { min-height:85px; }
  .track { position:absolute; width:4px; height:100%; top:0; }
  .LEFT { left:-2px; }
  .RIGHT { right:-2px; }
  .stacked .track { width:100%; height:4px; left:0; }
  .BOTTOM { top:auto; bottom:-2px; }
  .TOP { top:-2px; }
  .band { position:absolute; background:#ae89ff; top:var(--from); height:var(--size); width:100%; }
  .stacked .band { left:var(--from); width:var(--size); height:100%; top:0; }
  .track button,i { position:absolute; left:50%; top:var(--pos); transform:translate(-50%,-50%); width:14px; height:14px; min-height:0; min-width:0; border-radius:50%; padding:0; background:#bc9aff; border:1px solid #171922; touch-action:none; cursor:ns-resize; }
  .stacked button,.stacked i { top:50%; left:var(--pos); cursor:ew-resize; }
  .track i { pointer-events:none; background:#60f1bf; width:9px; height:9px; }
  label { display:flex; align-items:center; gap:10px; font-size:12px; margin-bottom:12px; }
  input { flex:1; accent-color:#60f1bf; }
  output { color:#60f1bf; }
</style>
