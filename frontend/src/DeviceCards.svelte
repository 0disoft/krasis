<script>
  import { destinationCards } from "./device-switch.js";
  let { peers, selected, back, bindings, switchAllowed, filesReady, shelfReady, act, t, locale } = $props();
  const others = $derived(destinationCards(peers, selected, back));
  const format = $derived(new Intl.DateTimeFormat(locale,{dateStyle:'short',timeStyle:'short'}));
</script>

{#if others.length}
  <section aria-label={t('other_devices')}>
    {#each others as p (p.fingerprint)}
      {@const id = p.fingerprint}
      {@const key = Object.keys(bindings ?? {}).find(k => bindings[k] === id)}
      <article aria-label={p.alias}>
        <div>
          <bdi title={p.alias}>{p.alias}</bdi>
          <small class:online={p.online}>{t(p.online ? 'device_online' : 'ws_offline')}
            {#if p.online && key} · Ctrl + Alt + {key}
            {:else if !p.online && p.lastSeenMillis} · {t('device_last_seen').replace('{time}',format.format(p.lastSeenMillis))}{/if}
          </small>
        </div>
        {#if p.online}
          <button class="destination" aria-label={t(back === id ? 'switch_back' : 'input_switch')+' · '+p.alias} disabled={!switchAllowed} onclick={() => act('connect',id)}>{t(back === id ? 'switch_back' : 'input_switch')}</button>
          <button disabled={!filesReady || !p.deviceFiles} onclick={() => act('files',id)}>{t('shelf_files')}</button>
          <button disabled={!shelfReady} onclick={() => act('shelf',id)}>{t('send_clip')}</button>
        {/if}
      </article>
    {/each}
  </section>
{/if}
<style>
  section {display:flex; gap:8px; overflow-x:auto; padding:2px; scroll-snap-type:x proximity}
  article {display:flex; box-sizing:border-box; max-width:100%; flex-wrap:wrap; align-items:center; gap:8px; padding:6px 10px; flex:none; scroll-snap-align:start}
  article + article { border-inline-start:1px solid var(--line); padding-inline-start:16px; }
  div {display:grid; gap:2px; margin-inline-end:6px}
  bdi {max-width:22ch; overflow:hidden; white-space:nowrap; text-overflow:ellipsis; font-size:14px; font-weight:600}
  small {color:var(--muted); font-size:12px}
  .online {color:#73ebbc}
  button {font-size:13px; min-height:32px; padding:5px 10px; white-space:nowrap}
  button:not(.destination):not(:hover) { background:transparent; color:#d7d8e9; }
  .destination {color:#e4d6ff; background:#332949}
  button:focus-visible { outline-offset:-2px; }
  @media(max-width:820px) {
    article {gap:4px; padding:4px 6px}
    button {padding:4px 6px; font-size:12px}
    bdi {max-width:14ch}
  }
</style>
