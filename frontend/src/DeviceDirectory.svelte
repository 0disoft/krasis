<script>
  import { groupDevices } from './device-groups.js';
  import InputShortcuts from './InputShortcuts.svelte';
  import ThreeDeviceLayout from './ThreeDeviceLayout.svelte';
  import DeviceStatus from './DeviceStatus.svelte';
  import SwitchBoard from './SwitchBoard.svelte';
  import { deviceName, contextualWorkspace, displayContext, recommendationMemory, rememberWorkspace, workspaceName } from './workspace-profiles.js';
  import WorkspaceProfiles from './WorkspaceProfiles.svelte';

  let { recoveryNames, displayPeers, shortcutModel, clipboard, inspect, peers, groups, groupsUnavailable, groupsLoading, save, switchTo, switchAllowed, activePeer, switching, requestReleasing, switchNotice, previewBridge, previewCanEdit, profileModel, locale, t } = $props();
  let layoutEditor = $state.raw();
  let switchBoard = $state.raw();
  async function movePeer(id, edge) {
    const result = await previewBridge.move(id, edge);
    if (result?.code === 'ok' && result.edge === edge) switchBoard?.applyPlacement(id, result);
    return result;
  }
  let mapVisible = $state(false);
  let directoryBody;
  let organize = $state(false);
  let display = $state(displayContext());
  let history = $derived.by(() => {
    void profileModel.digest;
    return recommendationMemory(display);
  });
  const suggestion = $derived(contextualWorkspace(profileModel.profiles, peers, history));
  function dismiss() {
    const id = suggestion;
    const at = Date.now();
    rememberWorkspace(display,id,true,at);
    history = [{id, display, dismissed:true, at}, ...history.filter(entry => entry.id !== id)];
  }
  const members = $derived(profileModel.profiles?.spaces?.[profileModel.profiles.active]?.members);
  const local = $derived(peers.filter(p => members && Object.hasOwn(members,p.fingerprint)));
  const grouped = $derived(groupDevices(peers.filter(p => !local.includes(p)), groups, locale));
  const sections = $derived(!organize ? [[null, peers]] : local.length ? [[null,local], ...grouped] : grouped);
  const names = $derived(grouped.map(([name]) => name).filter(Boolean));
  const dateFormat = $derived(new Intl.DateTimeFormat(locale, { dateStyle: 'short', timeStyle: 'short' }));
  let editing = $state('');
  let draft = $state('');
  let saving = $state(false);
  let status = $state('');

  async function submit(event) {
    event.preventDefault();
    if (saving || !editing) return;
    saving = true;
    status = await save(editing, draft);
    saving = false;
    if (status === 'ok') editing = '';
  }
</script>
<svelte:window onresize={() => display = displayContext()} />

<div class="dlg-head">
  <h2 id="device-directory-title">{t('device_directory')}</h2>
  {#if peers.length >= 2 && previewBridge}
    <button type="button" aria-pressed={mapVisible} onclick={() => {
      mapVisible = !mapVisible;
      directoryBody.scrollTop = 0;
    }}>{t('switch_board')}</button>
  {/if}
  <button type="button" aria-pressed={organize} disabled={groupsLoading || saving || profileModel.busy}
    onclick={() => { organize = !organize; editing = ''; status = ''; }}>{t('device_organize')}</button>
</div>
<div class="dlg-body" bind:this={directoryBody} class:indexed={peers.length > 1}>
  {#if peers.length > 1}
    <aside aria-label={t('device_directory')}>
      {#each peers as peer (peer.fingerprint)}
        <button class:connected={peer.inputConnected} onclick={() => {
          const row = document.getElementById('directory-' + peer.fingerprint);
          row?.focus({preventScroll:true});
          row?.scrollIntoView({block:'start'});
        }}><bdi>{deviceName(peer,profileModel.profiles)}</bdi></button>
      {/each}
    </aside>
  {/if}
  <div>
  {#if !peers.length}<p>{t('device_file_pair')}</p>{/if}
  {#if organize && groupsUnavailable}<p role="status">{t('device_groups_unavailable')}</p>{/if}
  {#if switchNotice}<p role="status">{t(switchNotice === 'agent_incompatible' ? 'input_switch_upgrade' : switchNotice)}</p>{/if}
  {#if mapVisible && peers.length >= 2 && previewBridge}
    <SwitchBoard bind:this={switchBoard} {peers} {t} {clipboard} {switchTo} profiles={profileModel.profiles}
      inspect={previewBridge.inspect} bindings={shortcutModel.keys} disabled={!switchAllowed || saving || !!switching} />
  {/if}
  {#if organize}<WorkspaceProfiles {...profileModel} {suggestion} {dismiss} {peers} {t} />{/if}
  {#each sections as [name, items] (name)}
    <section>
      {#if organize}<h3><bdi>{name === null ? t('ws_here') : name || t('device_ungrouped')}</bdi></h3>{/if}
      <ul>
        {#each items as peer (peer.fingerprint)}
          {@const current = peer.fingerprint === activePeer}
          <li class:current={current} id={"directory-" + peer.fingerprint} tabindex="-1">
            <div class="device-row">
              <div class="device-details">
                <div class="device-heading">
                  <strong><bdi>{deviceName(peer,profileModel.profiles)}</bdi></strong>
                  {#if current && peer.inputConnected}<span class="input-connected">{t('device_input_connected')}</span>{/if}
                  {#if peer.online}
                    {#if !current || !peer.inputConnected}<span>{t('device_online')}</span>{/if}
                  {:else if peer.lastSeenMillis}<span>{t('ws_offline')}</span>
                  {:else}<span>{t('device_presence_unknown')}</span>{/if}
                  </div>
                <div class="device-state">
                  {#if peer.lastSeenMillis}
                    <span>{t('device_last_seen').replace('{time}', () => dateFormat.format(peer.lastSeenMillis))}</span>
                  {/if}
                  {#if peer.online}
                    <span>{t(peer.deviceFiles ? 'device_files_supported' : 'device_files_not_advertised')}</span>
                  {/if}
                </div>
              </div>
              <div class="device-actions">
                {#if !current}
                  <button type="button" class="primary" disabled={!switchAllowed || saving || !!switching}
                    aria-label={t('input_switch_to').replace('{device}', () => peer.alias)}
                    onclick={() => switchTo(peer)}>{t(switching === peer.fingerprint ? (requestReleasing ? 'switch_progress_releasing_short' : 'switch_progress_requested') : 'input_switch')}</button>
                {/if}
                {#if previewBridge && peers.length >= 2 && layoutEditor?.canAdd(peer.fingerprint)}
                  <button type="button" onclick={() => layoutEditor.addPeer(peer.fingerprint)}>{t('route_add')}</button>
                {/if}
                {#if organize && editing !== peer.fingerprint}
                  <button type="button" disabled={saving || groupsUnavailable} onclick={() => {
                    editing = peer.fingerprint;
                    draft = groups?.[peer.fingerprint] ?? '';
                    status = '';
                  }}>{t('device_group_edit')}</button>
                {/if}
              </div>
            </div>
            <DeviceStatus monitors={previewBridge?.monitors} {recoveryNames} {peer} {clipboard} {inspect} {t} profiles={profileModel.profiles}/>
            {#if organize && editing === peer.fingerprint}
              <form onsubmit={submit}>
                <label>{t('device_group_name')}
                  <input list="device-group-names" bind:value={draft} disabled={saving} dir="auto" />
                </label>
                <button type="submit" class="primary" disabled={saving}>{t('device_group_save')}</button>
                <button type="button" disabled={saving} onclick={() => { editing = ''; status = ''; }}>{t('cancel')}</button>
              </form>
              <p class="group-hint">{t('device_group_empty')}</p>
            {/if}
          </li>
        {/each}
      </ul>
    </section>
  {/each}
  {#if organize && status}<p role="status">{t('device_group_status_' + status)}</p>{/if}
  {#if organize}<datalist id="device-group-names">
    {#each names as name (name)}<option value={name}></option>{/each}
  </datalist>{/if}
  {#if !organize && suggestion}
    <div class="directory-tools">
      <button class="suggestion" disabled={profileModel.busy || !!switching} onclick={() => profileModel.change('select',suggestion)}>
        {t('ws_suggest')} · {workspaceName(profileModel.profiles,suggestion,t)} →
      </button>
      <button onclick={dismiss}>{t("cancel")}</button>
    </div>
  {/if}
  {#if previewBridge && (organize || peers.length>=2)}<ThreeDeviceLayout shortcutOnly={shortcutModel.only} bind:this={layoutEditor} monitors={previewBridge.monitors} bindings={shortcutModel.keys} peers={displayPeers} inspect={previewBridge.inspect} move={movePeer} canEdit={previewCanEdit} read={previewBridge.read} save={previewBridge.save} {t} />{/if}
  {#if organize || peers.length >= 2 || Object.keys(shortcutModel.keys ?? {}).length}
    <InputShortcuts peers={displayPeers} model={shortcutModel} {t} />
  {/if}
  </div>
</div>

<style>
  aside { display:flex; gap:4px; overflow:auto; padding:4px; }
  aside button { flex:none; font-size:14px; text-align:start; justify-content:start; background:transparent; }
  aside button.connected { color:#9aedcf; background:#1b3937; }
  li:focus { outline:2px solid var(--accent); outline-offset:-2px; }
  @media(min-width:840px) {
    .indexed { display:grid; grid-template-columns:168px minmax(0,1fr); gap:22px; }
    aside { position:sticky; top:0; align-self:start; flex-direction:column; max-height:min(540px,calc(100dvh - 260px)); border-inline-end:1px solid var(--line); padding-inline-end:14px; }
    aside bdi { overflow-wrap:anywhere; min-width:0; }
  }
  section + section { margin-top: 14px; }
  h3 { margin: 0 0 6px; font-size: 14px; overflow-wrap: anywhere; }
  ul { list-style: none; margin: 0; padding: 0; }
  .directory-tools { display:flex; flex-wrap:wrap; gap:8px; align-items:center; padding-block:8px; justify-content:space-between; }
  .dlg-head { display:flex; align-items:center; flex-wrap:wrap; gap:8px; }
  h2 { margin-inline-end:auto; }
  .dlg-head button:not(:hover,[aria-pressed=true]) { background:transparent; color:#d6c6fa; }
  .dlg-head button, .directory-tools button { font-size:13px; padding:7px 12px; }
  .dlg-head button[aria-pressed=true] { background:#49396b; }
  .directory-tools button.suggestion { padding-inline:4px; text-align:left; overflow-wrap:anywhere; background:transparent; color:#d6baff; }
  .directory-tools button.suggestion:hover:not(:disabled) { background:#372d4c; }
  li { padding: 12px 0 8px; }
  li.current { border-inline-start:3px solid #73dfba; padding-inline-start:12px; }
  li + li, .directory-tools { border-top:1px solid var(--line); }
  .device-actions:empty { display:none; }
  .device-row, .device-actions, form { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
  .device-row { padding:0; gap:10px; justify-content: space-between; }
  .device-details { flex:1 1 240px; min-width: 0; overflow-wrap: anywhere; }
  .device-heading { display:flex; align-items:baseline; flex-wrap:wrap; gap:4px 12px; font-size:13px; color:var(--muted); }
  .device-heading strong { font-size:16px; color:#f4f4fc; }
  .device-state { display: flex; flex-wrap: wrap; column-gap: 10px; row-gap: 3px; margin-top: 4px; font-size: 13px; color: var(--muted); }
  .input-connected { color: #93edb7; }
  form { margin-top: 10px; }
  form label { flex: 1 1 170px; min-width: 0; margin: 0; }
  form input { display: block; width: 100%; }
  .group-hint { margin: 6px 0 0; font-size: .87em; color: var(--muted); }
</style>
