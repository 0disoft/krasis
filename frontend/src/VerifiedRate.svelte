<script>
  import { verifiedRate } from './file-rate.js';
  let { job, size, locale, t } = $props();
  function duration(seconds) {
    const unit = seconds >= 3600 ? 'hour' : seconds >= 60 ? 'minute' : 'second';
    return new Intl.NumberFormat(locale,{style:'unit',unit,unitDisplay:'short',maximumFractionDigits:1})
      .format(seconds/(unit==='hour'?3600:unit==='minute'?60:1));
  }
  let sample = $state.raw(null);
  let previous;
  $effect(() => {
    previous = verifiedRate(previous, job, performance.now());
    sample = previous;
    const timer = setTimeout(() => { sample = null; }, 5000);
    return () => clearTimeout(timer);
  });
</script>
{#if job.link && job.resumeSeconds > 0}
  <span>{t('file_resume_window').replace('{time}',duration(job.resumeSeconds))}</span>
{:else if sample?.rate > 0}
  <span>{size(sample.rate)}/s</span>
  {#if sample.remaining > 0}<span>{t('file_time_left').replace('{time}',duration(sample.remaining))}</span>{/if}
{/if}
