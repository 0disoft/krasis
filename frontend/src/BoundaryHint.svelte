<script>
  import { boundaryHint } from './boundary-check.js';
  import { oppositeEdge } from './edge-overlap.js';
  import { edges } from './switch-layout.js';
  let { layout, peer, planned = false, changed = false, shortcutOnly = false, name = false, t } = $props();
  let now = $state(Date.now());
  $effect(() => {
    const expires = layout?.boundary?.expires;
    const start = Date.now();
    now = start;
    if (expires > start && expires <= start + 6000) {
      const timer = setTimeout(() => now = Date.now(), expires - start + 1);
      return () => clearTimeout(timer);
    }
  });
  const reason = $derived(shortcutOnly ? 'shortcut' : changed ? 'draft' : boundaryHint(layout, peer, now));
</script>
<small class="boundary-hint" class:warning={['direction','overlap','windows_wait','permission','busy','shortcut'].includes(reason)}>
  {#if name && peer}<bdi>{peer.alias}</bdi> · {/if}
  {#if planned && !changed}{t('boundary_draft')} · {/if}
  {t('boundary_'+reason)}{#if reason === 'direction'}{' · '+t(edges[oppositeEdge[layout.edge]])}{/if}
</small>
<style>
  .boundary-hint { display:block; line-height:1.5; font-size:13px; color:var(--muted); margin-block:4px; overflow-wrap:anywhere; }
  .warning { color:#ffc690; }
</style>
