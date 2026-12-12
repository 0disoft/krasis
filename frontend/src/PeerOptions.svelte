<script>
  let { peers } = $props();
</script>

{#each peers as peer (peer.fingerprint)}
  <option value={peer.fingerprint}>{peer.alias}</option>
{/each}
