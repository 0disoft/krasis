export const oppositeEdge = Object.freeze({ LEFT:'RIGHT', RIGHT:'LEFT', TOP:'BOTTOM', BOTTOM:'TOP' });

export function validEdgeSpan(span) {
  return !!span && Number.isInteger(span.start) && Number.isInteger(span.end) &&
    span.start >= 2 && span.end <= 98 && span.end - span.start >= 5;
}

export function validOverlap(overlap) {
  return validEdgeSpan(overlap?.local) && validEdgeSpan(overlap?.remote);
}

export function parseEdgeProfile(raw) {
  if (typeof raw !== 'string' || !/^(LEFT|RIGHT|TOP|BOTTOM)(:[1-9][0-9]?){4}$/u.test(raw)) return null;
  const [edge, a, b, c, d] = raw.split(':');
  const value = { edge, local:{start:Number(a), end:Number(b)}, remote:{start:Number(c), end:Number(d)} };
  return validOverlap(value) ? value : null;
}

export function matchingOverlap(edge, peer) {
  const theirs = parseEdgeProfile(peer?.edgeProfile);
  if (!theirs || !Object.hasOwn(oppositeEdge, edge) || oppositeEdge[edge] !== theirs.edge) return null;
  return { local:theirs.remote, remote:theirs.local };
}

export function overlapNotice(edge, saved, peer) {
  const local = validOverlap(saved);
  if (!local && !parseEdgeProfile(peer?.edgeProfile)) return '';
  if (!Object.hasOwn(oppositeEdge, edge)) return '';
  if (!peer?.platform && !peer?.overlapAvailable) return 'overlap_waiting_peer';
  if (!peer.overlapAvailable) return 'overlap_peer_unsupported';
  const mirror = matchingOverlap(edge, peer);
  if (!local || !mirror ||
      mirror.local.start !== saved.local.start || mirror.local.end !== saved.local.end ||
      mirror.remote.start !== saved.remote.start || mirror.remote.end !== saved.remote.end) return 'overlap_mismatch';
  return '';
}
