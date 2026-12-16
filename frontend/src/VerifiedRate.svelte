<script>
  import { verifiedRate } from './file-rate.js';
  let { job, size } = $props();
  let sample = $state.raw(null);
  let previous;
  $effect(() => {
    previous = verifiedRate(previous, job, performance.now());
    sample = previous;
    const timer = setTimeout(() => { sample = null; }, 5000);
    return () => clearTimeout(timer);
  });
</script>
{#if sample?.rate > 0}<span>{size(sample.rate)}/s</span>{/if}
