<script>
  import Icon from './Icon.svelte';
  let { t, incomingFileCount, offerCount, devicesReady, filesReady, shelfReady, openDeviceDirectory,
    openDeviceFiles, openShelf, openUpdates, updatePending, diagnose, settings, about } = $props();
  let expanded = $state(false);
  let trigger, group;
  function dismiss(event) {
    if (expanded && !group.contains(event.target)) expanded = false;
  }
  function close() {
    expanded = false;
    trigger.focus();
  }
  function navigate(event) {
    if (!expanded || !group.contains(event.target) || event.altKey || event.metaKey || event.ctrlKey) return;
    const keys = ['ArrowLeft','ArrowRight','ArrowUp','ArrowDown','Home','End'];
    if (!keys.includes(event.key)) return;
    const buttons = [...group.querySelectorAll('#more-actions button')];
    const current = buttons.indexOf(event.target);
    const step = ['ArrowLeft','ArrowUp'].includes(event.key) ? -1 : 1;
    let next = (current + step + buttons.length) % buttons.length;
    if (event.key === 'Home' || (current === -1 && step > 0)) next = 0;
    if (event.key === 'End' || (current === -1 && step < 0)) next = buttons.length - 1;
    event.preventDefault();
    buttons[next].focus();
  }
  function choose(action) {
    close();
    action();
  }
</script>

<svelte:window onpointerdown={dismiss} onfocusin={dismiss} onkeydown={event => {
  if (shelfReady && !event.defaultPrevented && !event.repeat && !event.isComposing &&
      event.ctrlKey && event.shiftKey && !event.altKey && !event.metaKey && event.code === 'KeyY' &&
      !document.querySelector('dialog[open]') && !event.target?.closest?.('input, textarea, [contenteditable]')) {
    event.preventDefault();
    expanded = false;
    openShelf();
  }
  navigate(event);
  if (expanded && event.key === 'Escape') { event.preventDefault(); close(); }
}} />
<section class="workspace-actions" aria-label={t('workspace_actions')}>
  <button aria-haspopup="dialog" disabled={!devicesReady} onclick={openDeviceDirectory}>
    <Icon name="monitor" size={19} /><span>{t('device_directory')}</span>
  </button>
  <button aria-haspopup="dialog" disabled={!filesReady} onclick={openDeviceFiles}>
    <Icon name="paper-plane-tilt" size={19} />{t('device_files')}
    {#if incomingFileCount}<span class="badge">{incomingFileCount}</span>{/if}
  </button>
  <button aria-haspopup="dialog" title="Ctrl+Shift+Y" aria-keyshortcuts="Control+Shift+Y" disabled={!shelfReady} onclick={openShelf}>
    <Icon name="file-text" size={19} />{t('shelf_short')}{#if offerCount}<span class="badge">{offerCount}</span>{/if}
  </button>
  <button aria-haspopup="dialog" onclick={openUpdates}>
    <Icon name="arrows-clockwise" size={19} />{t('update_short')}
    {#if updatePending}<span class="badge" title={t('update_pending_hint')} aria-label={t('update_pending_hint')} role="img">↑</span>{/if}
  </button>
  <div class="more" bind:this={group}>
    <button bind:this={trigger} aria-expanded={expanded} aria-controls="more-actions" onclick={() => expanded = !expanded}>
      <span class="dots" aria-hidden="true">•••</span>{t('more_actions')}
    </button>
    <div id="more-actions" role="group" aria-label={t('more_actions')} hidden={!expanded}>
      <button aria-haspopup="dialog" onclick={() => choose(diagnose)}><Icon name="warning-circle" size={18} />{t('diag_title')}</button>
      <button aria-haspopup="dialog" onclick={() => choose(settings)}><Icon name="gear-six" size={18} />{t('settings')}</button>
      <button aria-haspopup="dialog" onclick={() => choose(about)}><Icon name="info" size={18} />{t('about_app')}</button>
    </div>
  </div>
</section>

<style>
  .workspace-actions { display:grid; grid-template-columns:repeat(5,minmax(0,1fr)); gap:4px; padding:4px; background:#252833; border-radius:12px; }
  button { width:100%; min-width:0; min-height:40px;  background:transparent; color:#d7dae6; font-size:14px; padding:6px; gap:8px; white-space:nowrap; }
  button:hover:not(:disabled),button[aria-expanded=true] { background:#393c4b; }
  button:focus-visible { outline-offset:-2px; }
  button span:first-of-type:not(.badge,.dots) { overflow:hidden; text-overflow:ellipsis; }
  .dots { letter-spacing:1px; }
  .badge { min-width:18px; padding:1px 4px; border-radius:12px; color:#26143d; background:#d1b6ff; font-size:12px; font-weight:700; }
  .more { position:relative; }
  #more-actions { position:absolute; bottom:calc(100% + 6px); right:0; z-index:3; min-width:208px; border:1px solid #494d5b; background:#242731; border-radius:12px; padding:5px; box-shadow:0 8px 28px #0006; }
  #more-actions:not([hidden]) { display:flex; flex-direction:column; width:max-content; max-width:calc(100vw - 48px); }
  #more-actions button { justify-content:flex-start; width:auto; padding-inline:14px; white-space:normal; }
  #more-actions button:last-child { color:#c7cbda; margin-top:6px; position:relative; }
  #more-actions button:last-child::before { content:''; position:absolute; top:-4px; inset-inline:10px; border-top:1px solid #424553; }
  @media(max-height:520px) { .workspace-actions { padding:2px; } }
  @media(max-width:820px) { button { font-size:13px; gap:5px; padding-inline:2px; } }
  @media(max-width:620px) { .workspace-actions > button :global(.icon),.dots { display:none; } }
</style>
