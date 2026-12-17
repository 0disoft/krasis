<script>
  import { onMount } from 'svelte';
  import { edges, canMove, validPair } from './switch-layout.js';

  import MonitorBoundary from './MonitorBoundary.svelte';
  let { monitors, bindings, peers, canEdit, read, save, inspect, move, t } = $props();
  let loaded = $state(false), saving = $state(false), open = $state(false);
  let status = $state(''), saved = $state({}), layouts = $state.raw({});
  let first = $state(''), second = $state(''), third = $state(''), moving = $state('');
  let revision = $state(0);
  let dragging = '', proposal = $state.raw();
  const four = $derived(saved.fourAvailable && (peers.length>=3 || !!third));
  const ids = $derived(four ? [first,second,third] : [first,second]);
  const chosen = $derived(ids.slice(0,third && four ? 3 : 2));
  const enabled = $derived(!!saved.layout?.first);
  const editable = $derived(canEdit && loaded && saved.code === 'ok' && !saving && !enabled);
  const valid = $derived(validPair(chosen,layouts,peers));
  const byId = id => peers.find(p => p.fingerprint === id);
  const allowed = (id,edge) => editable && !!byId(id) && canMove(layouts[id],null,edge) && !ids.some(other=>other!==id && layouts[other]?.edge===edge);
  const codes = ['preview_unsupported','preview_upgrade','preview_missing_layout','preview_same_edge','preview_disconnect_first','unavailable','preview_enabled','preview_disabled','edge_saved','preview_changed'];

  function apply(result) {
    saved = result;
    first = result.layout?.first ?? '';
    second = result.layout?.second ?? '';
    third = result.layout?.third ?? '';
    status = result.code;
  }

  onMount(() => {
    let current = true;
    read().then(result => {
      if (current) apply(result);
    }).catch(() => {
      if (current) status = 'unavailable';
    }).finally(() => {
      if (current) loaded = true;
    });
    return () => { current = false; };
  });

  $effect(() => {
    if (!open || !loaded) { proposal = undefined; return; }
    const selected = ids.filter(Boolean);
    void revision;
    moving = '';
    proposal = undefined;
    layouts = {};
    let current = true;
    Promise.all(selected.map(async id => [id,await inspect(id)])).then(rows => {
      if (current) layouts = Object.fromEntries(rows);
    }).catch(() => { if (current) status = 'unavailable'; });
    return () => { current = false; };
  });

  function preview(edge) {
    if (!allowed(moving,edge)) return;
    proposal = {id:moving, from:layouts[moving].edge, edge};
  }
  async function place() {
    if (!proposal || !allowed(proposal.id,proposal.edge)) return;
    const {id,from,edge} = proposal;
    saving = true;
    try {
      // Re-read all participating edges before committing the preview.
      const fresh = Object.fromEntries(await Promise.all(ids.filter(Boolean).map(async key => [key, await inspect(key)])));
      if (!canEdit || !open || proposal?.id !== id || fresh[id]?.edge !== from ||
        !canMove(fresh[id],null,edge) || ids.some(key => key && key !== id && (fresh[key]?.code !== 'ok' || fresh[key]?.edge === edge))) {
        status = 'preview_changed';
        return;
      }
      const result = await move(id,edge);
      status = result?.code === 'ok' && result.edge === edge ? 'edge_saved' : 'unavailable';
    } catch { status = 'unavailable'; }
    finally { saving = false; revision++; }
  }

  async function change() {
    if (!loaded || !canEdit || saving || proposal || (!enabled && (!editable || !valid))) return;
    saving = true;
    const disable = enabled;
    try {
      const result = await save(disable ? '' : first, disable ? '' : second,disable || !four ? '' : third);
      if (result.code === 'ok') {
        apply(result);
        status = four ? '' : disable ? 'preview_disabled' : 'preview_enabled';
      } else status = codes.includes(result.code) ? result.code : 'unavailable';
    } catch { status = 'unavailable'; }
    finally { saving = false; revision++; }
  }
</script>

{#if peers.length >= 2 || enabled}
  <details bind:open>
    <summary>{t(four?'preview_four':'preview_title')} {enabled ? ' · '+t('clipboard_enabled') : ''}</summary>
    {#if !['preview_unsupported','preview_upgrade'].includes(status)}
      <p>{t(four?'preview_four_help':'preview_help')}</p>
      {#if !canEdit}<p>{t('preview_disconnect_first')}</p>{/if}
      <div class="pair">
        {#each ids as id,i}
          <label>{t(['preview_first','preview_second','preview_third'][i])}
            <select value={id} disabled={!editable} onchange={event => {
              if (i===2) third = event.currentTarget.value; else if (i) second = event.currentTarget.value; else first = event.currentTarget.value;
              status = '';
            }}>
              <option value="">{t('choose')}</option>
              {#each peers as peer (peer.fingerprint)}
                <option value={peer.fingerprint} disabled={ids.some((other,j)=>j!==i && other===peer.fingerprint)}>{peer.alias}</option>
              {/each}
            </select>
          </label>
        {/each}
      </div>
      {#if first || second}
        {#if editable}<p>{t('edge_edit')}</p>{/if}
        <div class="board">
          <div class="center">{t('local')}</div>
          {#each Object.keys(edges) as edge}
            {@const occupied = ids.filter(id => layouts[id]?.edge === edge)}
            <div class="slot" data-edge={edge} class:available={allowed(moving,edge)}
              role="group" aria-label={t(edges[edge])}
              ondragover={e => { if (dragging && dragging===moving && allowed(moving,edge)) e.preventDefault(); }}
              ondrop={e => { e.preventDefault(); if (dragging && dragging===moving) preview(edge); }}>
              {#if !occupied.length}
                <button disabled={!allowed(moving,edge)} onclick={() => preview(edge)}>{t(edges[edge])}
                  {#if proposal?.edge === edge}<br /><bdi>{byId(proposal.id)?.alias}</bdi>{/if}</button>
              {:else}
                {#each occupied as id}
                  {@const info = layouts[id]}
                  {@const peer = byId(id)}
                  {@const band = info.overlap?.local}
                  {@const key = Object.keys(bindings ?? {}).find(k => bindings[k] === id)}
                  <button class="screen" class:chosen={moving===id} disabled={!editable}
                    draggable={editable} aria-pressed={moving===id}
                    ondragend={() => dragging=''}
                    ondragstart={e => {proposal=undefined; dragging=id; moving=id; e.dataTransfer.setData('text/plain','Krasis');}}
                    onclick={() => {proposal=undefined; moving = moving===id ? '' : id}}>
                    <bdi>{peer?.alias ?? '—'}</bdi>
                    {#if key}<small>Ctrl + Alt + {key}</small>{/if}
                    <small class:online={peer?.online}>{t(peer?.online ? 'device_online' : peer?.lastSeenMillis ? 'ws_offline' : 'ws_unknown')}</small>
                    <span class="band"><i style:left={(band?.start ?? 0)+'%'} style:width={band ? (band.end-band.start)+'%' : '100%'}></i></span>
                    {#if band}<small>{band.start}–{band.end}%</small>{/if}
                  </button>
                {/each}
              {/if}
            </div>
          {/each}
        </div>
        {#if proposal && editable}
          <p role="status"><bdi>{byId(proposal.id)?.alias}</bdi> · {t(edges[proposal.from])} → {t(edges[proposal.edge])}</p>
          <button onclick={place}>{t('apply_edge')}</button>
          <button onclick={() => proposal = undefined}>{t('cancel')}</button>
        {:else if open && moving && layouts[moving]?.edge && monitors}
          {#key moving}<MonitorBoundary bridge={monitors} edge={layouts[moving].edge} disabled={!editable} {t} />{/key}
        {/if}
        {#if ids.some(id=>layouts[id] && layouts[id].code!=='ok')}<p>{t('preview_missing_layout')}</p>
        {:else if chosen.every(id=>layouts[id]?.edge) && !valid}<p>{t('preview_same_edge')}</p>{/if}
      {/if}
      <button class="primary" disabled={!canEdit || !loaded || saving || !!proposal || (!enabled && (!editable || !valid))} onclick={change}>{t(enabled ? 'preview_disable' : 'preview_enable')}</button>
    {/if}
    {#if codes.includes(status)}<p role="status">{t(status)}</p>{/if}
  </details>
{/if}

<style>
  details { border:1px solid var(--line); border-radius:10px; padding:12px; margin-bottom:14px; }
  summary { cursor:pointer; font-weight:600; }
  p { margin:8px 0; color:var(--muted); font-size:13px; }
  .pair { display:flex; gap:8px; margin:10px 0; }
  label { flex:1; min-width:0; }
  select { display:block; width:100%; }
  .board { display:grid; grid-template-columns:repeat(3,minmax(0,1fr)); gap:6px; margin-bottom:10px; }
  .center { grid-area:2/2; display:grid; place-items:center; background:#303341; border-radius:8px; }
  [data-edge=TOP] { grid-area:1/2; } [data-edge=BOTTOM] { grid-area:3/2; }
  [data-edge=LEFT] { grid-area:2/1; } [data-edge=RIGHT] { grid-area:2/3; }
  .slot button { width:100%; font-size:13px; min-height:52px; padding:5px; }
  .available button,.chosen { border-color:#ae89ff; background:#423357; }
  button.screen { display:grid; grid-template-columns:minmax(0,1fr); overflow-wrap:anywhere; white-space:normal; gap:3px; opacity:1; }
  .screen[draggable=true] { cursor:grab; }
  .online { color:#71e5ac; }
  .band { background:#464855; height:4px; position:relative; }
  i { position:absolute; height:100%; background:#bb9aff; }
</style>
