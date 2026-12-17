<script>
  import { appReleaseNotice } from './app-settings-bridge.js';
  let { networkNotice, shortcutNotice, layoutError, t, locale, linux, linuxRecovering, linuxRecoveryError, error, snapshot, diagnose, settings, maintenanceNotice, uiReplacement, uiReplacementBusy, retryUIReplacement, setupNotice, busy, available, refreshInput, appSettingsCode, releaseState, updatePhase, releasePreferences, readyReleaseGeneration } = $props();
</script>

<div class="notices">
    {@render networkNotice?.()}
    {#if shortcutNotice}<div role="status">{t(shortcutNotice)}</div>{/if}
    {#if linuxRecovering}
      <p class="placement-hint" role="status">{t('linux_recovering')}</p>
    {:else if linuxRecoveryError || error}
      {#if linux && error.startsWith('linux_recovery_attempt_')}
        <p class="placement-hint" role="status">{t(error)}</p>
      {:else}
        <p class="fault-banner" role="alert">
          {t(linuxRecoveryError || error)}
          {#if snapshot.state === 'FAULTED' || error === 'recovery_exhausted'}
            <button onclick={diagnose}>{t('diag_title')}</button>
          {/if}
        </p>
      {/if}
    {/if}
	{#if snapshot.resumeState === 'FAILED'}<p class="release-notice" role="status">{t('resume_save_failed')}</p>{/if}
    {#if !linux && maintenanceNotice}<p class="release-notice" role="status">{maintenanceNotice}</p>{/if}
  {#if ['PREPARING','PENDING','APPLYING','APPLIED','FAILED'].includes(uiReplacement.state)}
    <p class="release-notice" role="status">{#if !uiReplacement.fresh}{t('ui_replacement_stale')} · {/if}{t('ui_replacement_' + uiReplacement.state)} · g{uiReplacement.generation}
      {#if uiReplacement.canRetry}<button disabled={uiReplacementBusy} onclick={retryUIReplacement}>{t('ui_replacement_retry')}</button>{/if}
    </p>
  {/if}
  {#if !linux && setupNotice.key}
    <p class="fault-banner" role="status">{t(setupNotice.key)} {#if !linux && setupNotice.action}<button disabled={busy || !available} onclick={refreshInput}>{t(setupNotice.action)}</button>{/if}</p>
  {/if}
  {#if snapshot.boundaryBlocked}<p class="placement-hint" role="status">{t(`boundary_${snapshot.boundaryBlocked}`)}</p>{/if}
  {#if !['ok','checking'].includes(appSettingsCode)}<p class="fault-banner" role="alert">{t(['startup_failed','start_menu_failed','recovery_failed','save_failed','rollback_failed'].includes(appSettingsCode) ? `settings_${appSettingsCode}` : 'settings_failed')} <button onclick={settings}>{t('settings')}</button></p>{/if}
  {#if releaseState === 'AVAILABLE' ||
    (releaseState === 'READY' && (updatePhase !== 'WAITING_SAFE_APPLY' || releasePreferences?.autoUpdate !== true)) ||
    ((!snapshot.updatePhase || readyReleaseGeneration > 0) && ['CHECKING','DOWNLOADING','FAILED','INSTALL_FAILED','CANCELLED'].includes(releaseState))}<p class="release-notice" role="status">{appReleaseNotice(releaseState, releasePreferences, locale, readyReleaseGeneration)}</p>{/if}
  {#if layoutError}<p role="status">{t(layoutError)}</p>{/if}
</div>
<style>

  .notices { max-height:20dvh; overflow:auto; display:grid; gap:4px; }
  .notices p { margin:0; font-size:13px; overflow-wrap:anywhere; }
  .fault-banner { padding:6px 10px; }
  button { padding:5px 10px; margin-left:auto; white-space:nowrap; font-size:13px; }
</style>
