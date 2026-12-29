<script>
  import { onMount } from 'svelte';
  let { bridge, fp, t } = $props();
  let host = $state(''), original = $state(''), status = $state(''), busy = $state(false);
  let speed = $state(0);
  async function updateSpeed(next) {
    gestureBusy = true;
    try {
      gestureFailed = !await bridge.setSpeed(fp,next);
      if (!gestureFailed) speed = next;
    } catch { gestureFailed = true; }
    finally { gestureBusy = false; }
  }
  let gesture = $state('unsupported'), gestureBusy = $state(false), gestureFailed = $state(false);
  let report = $state(''), feedback = $state('');
  async function inspect(action) {
    if (busy) return;
    busy = true;
    feedback = '';
    try {
      if (action === 'features') {
        report = '';
        const result = await bridge.features(fp);
        if (!['supported','local_update','peer_update','not_advertised','unknown'].includes(result?.files)) throw new Error();
        report = 'feature_' + result.files;
      } else if (action === 'offer') {
        if (!await bridge.offer(fp)) throw new Error();
        feedback = 'name_offered';
      } else {
        const value = await bridge.suggest(fp);
        if (!value) throw new Error();
        host = value;
        status = 'ready';
      }
    } catch { feedback = action === 'features' ? 'feature_unknown' : 'name_unavailable'; }
    finally { busy = false; }
  }
  async function updateGesture(value) {
    gestureBusy = true;
    try {
      gestureFailed = !await bridge.setGesture(fp,value);
      if (!gestureFailed) gesture = value;
    } catch { gestureFailed = true; }
    finally { gestureBusy = false; }
  }
  let active = true;
  let loadFailed = $state(false);
  async function loadName() {
    if (busy || status) return;
    busy = true;
    try {
      const value = await bridge.load(fp);
      if (!active) return;
      if (value?.code === 'ok' && typeof value.host === 'string') {
        host = original = value.host;
        status = 'ready';
      } else if (value?.code === 'listener') {
        status = 'listener';
      }
    } catch {
      // A rejected bridge call and an unavailable result both leave the role unknown.
    } finally {
      if (active) {
        loadFailed = !status;
        busy = false;
      }
    }
  }
  let speedLoadFailed = $state(false), gestureLoadFailed = $state(false);
  async function loadSpeed() {
    speedLoadFailed = false;
    try {
      const value = await bridge.speed(fp);
      if (active) speed = value;
    } catch {
      if (active) speedLoadFailed = true;
    }
  }
  async function loadGesture() {
    gestureLoadFailed = false;
    try {
      const value = await bridge.gesture(fp);
      if (!active) return;
      if (['','double','hold'].includes(value)) gesture = value;
      else gestureLoadFailed = true;
    } catch {
      if (active) gestureLoadFailed = true;
    }
  }
  onMount(() => {
    void loadSpeed();
    void loadGesture();
    void loadName();
    return () => { active = false; };
  });
  async function save(event) {
    event.preventDefault();
    if (busy || original === host) return;
    // Never submit a clipped prefix as a valid 63-character label plus ".local".
    if (host.trim().length > 69) {
      status = 'failed';
      return;
    }
    busy = true;
    try {
      const v = await bridge.save(fp,host);
      if (v?.code !== 'ok' || typeof v.host !== 'string') throw new Error();
      original = host = v.host;
      status = 'saved';
    } catch { status = 'failed'; }
    finally { busy = false; }
  }
</script>
{#if loadFailed}
  <p role="alert">{t('recovery_name')} · {t('prefs_unavailable')}</p>
  <button type="button" disabled={busy} onclick={loadName}>{t('refresh')}</button>
{:else if status === 'listener'}
  <p>{t('recovery_listener')}</p>
  <button disabled={busy} onclick={() => inspect('offer')}>{t('name_offer')}</button>
{:else if status}
  <form onsubmit={save}>
    <label>{t('recovery_name')}
      <input bind:value={host} placeholder="laptop.local" autocapitalize="off"
        autocomplete="off" spellcheck="false" disabled={busy} oninput={() => status='ready'} />
    </label>
    <button disabled={busy || host === original}>{t('shelf_save')}</button>
    <button type="button" disabled={busy || host !== original} onclick={() => inspect('suggest')}>{t('name_suggest')}</button>
    <small>{t('recovery_help')}</small>
    <span role="status">{status === 'failed' ? t('recovery_error') : status === 'saved' ? t('recovery_saved') : ''}</span>
  </form>
{/if}
{#if status}
  <button disabled={busy} onclick={() => inspect('features')}>{t('feature_check')}</button>
  {#if report}<p role="status">{t(report)}</p>{/if}
  {#if feedback}<p role="status">{t(feedback)}</p>{/if}
{/if}
{#snippet retrySetting(label, retry)}
  <p role="alert">{t(label)} · {t('prefs_unavailable')}</p>
  <button type="button" onclick={retry}>{t('refresh')} · {t(label)}</button>
{/snippet}
{#if speedLoadFailed}
  {@render retrySetting('speed_next', loadSpeed)}
{:else if speed}
  <label>{t('speed_next')}
    <select value={speed} disabled={gestureBusy} onchange={e => {
      const next = Number(e.currentTarget.value);
      e.currentTarget.value = String(speed);
      void updateSpeed(next);
    }}>
      {#each [50,75,100,125,150,175,200] as value}<option {value}>{value}%</option>{/each}
    </select>
  </label>
{/if}
{#if gestureLoadFailed}
  {@render retrySetting('gesture_next', loadGesture)}
{:else if gesture !== 'unsupported'}
  <label>{t('gesture_next')}
    <select value={gesture} disabled={gestureBusy} onchange={e => {
      const next = e.currentTarget.value;
      e.currentTarget.value = gesture;
      void updateGesture(next);
    }}>
      <option value="">{t('gesture_push')}</option>
      <option value="double">{t('gesture_double')}</option>
      {#if !bridge.linux}<option value="hold">{t('gesture_hold')}</option>{/if}
    </select>
  </label>
{/if}
{#if gestureFailed}<p role="alert">{t('prefs_unavailable')}</p>{/if}
<style>
 form { display:flex; flex-wrap:wrap; gap:8px; align-items:end; margin-block:10px }
 label { display:grid; flex:1; min-width:min(180px,100%); gap:5px }
 input { width:100%; min-width:0; box-sizing:border-box; padding:8px; color:inherit; background:var(--bg); border:1px solid var(--line); border-radius:6px; font:inherit }
 small,span { flex-basis:100% }
</style>
