export function recoveryAdvice(reason) {
  if (typeof reason !== 'string') return 'rd_check';
  if (reason === 'address_authenticating') return 'rc_authenticating';
  if (reason === 'address_auth_failed') return 'rc_identity';
  if (['address_save_failed', 'address_discovery_unavailable', 'address_discovery_exhausted'].includes(reason)) return reason;
  if (reason.startsWith('reconnect_acquire_tls_') || reason.startsWith('reconnect_trust_')) return 'rc_identity';
  if (reason === 'reconnect_acquire_network_refused') return 'rc_refused';
  if (reason === 'reconnect_heartbeat_timeout' || reason.endsWith('_timeout')) return 'rc_timeout';
  if (reason.startsWith('reconnect_acquire_network_')) return 'address_discovery_unavailable';
  return 'rc_failed';
}

export function recoveryEvents(progress, now) {
  if (!Array.isArray(progress?.events)) return [];
  return progress.events.slice(0,6).filter(e =>
    Number.isSafeInteger(e?.started) && e.started > 0 && e.started <= now &&
    Number.isSafeInteger(e.attempts) && e.attempts > 0 &&
    (e.finished === undefined || (Number.isSafeInteger(e.finished) && e.finished >= e.started && e.finished <= now))
  ).map(e => ({
    started:e.started, finished:e.finished, attempts:e.attempts,
    seconds:Math.round(((e.finished ?? now)-e.started)/1000),
    advice:recoveryAdvice(e.reason), updated:e.updated === true,
    stopped:e.stopped === true, initial:e.initial === true
  }));
}

export function recoveryView(sample,state,now) {
  if (!sample || sample.value?.link !== state || now < sample.at || now-sample.at > 3500) return;
  const p = sample.value.progress;
  const event = recoveryEvents(p,now)[0];
  if (!event || event.stopped) return;
  if (state === 'CONNECTED') {
    if (!p.restored || !event.finished || event.finished-event.started < 2000 || now-event.finished >= 8000) return;
    return event;
  }
  if (state !== 'RECONNECTING' || event.finished || now-event.started < 2000) return;
  const wait = Number.isSafeInteger(p.next) && p.next > now ? Math.ceil((p.next-now)/1000) : 0;
  return {...event, wait, canRetry:p.canRetry === true && wait > 0,
    searching:p.searching === true, verifying:!wait && event.advice === 'rc_authenticating',
    urgent:['address_save_failed','rc_identity'].includes(event.advice), prolonged:now-event.started >= 15000};
}
