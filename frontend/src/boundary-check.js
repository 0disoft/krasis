const reasons = new Set(['prepared','second_push','legacy','direction','overlap','windows_wait','permission','busy']);

export function readBoundary(value) {
  if (value?.reason === 'offline') return {reason:'offline'};
  if (!reasons.has(value?.reason) || !Number.isSafeInteger(value.expires) || value.expires <= 0) return;
  return {reason:value.reason, expires:value.expires};
}

export function boundaryHint(layout, peer, now) {
  const check = layout?.boundary;
  if (!peer || layout?.code !== 'ok' || !check) return 'unknown';
  if (check.reason === 'offline' || peer.online !== true) return 'offline';
  if (check.expires <= now || check.expires > now + 6000) return 'unknown';
  return check.reason;
}
