<script>
  import { groupDevices } from './device-groups.js';

  let { peers, groups, locale, t } = $props();
  const grouped = $derived(groupDevices(peers, groups, locale));
</script>

{#snippet options(items)}
  {#each items as peer (peer.fingerprint)}
    <option value={peer.fingerprint}>{peer.alias}</option>
  {/each}
{/snippet}

{#each grouped as [name, items] (name)}
  {#if name || grouped.length > 1}
    <optgroup label={name || t('device_ungrouped')}>{@render options(items)}</optgroup>
  {:else}
    {@render options(items)}
  {/if}
{/each}
