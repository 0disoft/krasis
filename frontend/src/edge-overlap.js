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

export function peerOverlapSuggestion(peer) {
  if (peer?.overlapAvailable !== true) return null;
  const theirs = parseEdgeProfile(peer.edgeProfile);
  if (!theirs) return null;
  return { edge:oppositeEdge[theirs.edge], overlap:{ local:theirs.remote, remote:theirs.local } };
}

export function overlapNotice(edge, saved, peer) {
  const local = validOverlap(saved);
  const suggestion = peerOverlapSuggestion(peer);
  if (!local && !suggestion) return '';
  if (!Object.hasOwn(oppositeEdge, edge)) return '';
  if (!peer?.platform && !peer?.overlapAvailable) return 'overlap_waiting_peer';
  if (!peer.overlapAvailable) return 'overlap_peer_unsupported';
  if (!suggestion) return 'overlap_peer_segment_unavailable';
  if (suggestion.edge !== edge) return 'overlap_direction_mismatch';
  const mirror = suggestion.overlap;
  if (!local ||
      mirror.local.start !== saved.local.start || mirror.local.end !== saved.local.end ||
      mirror.remote.start !== saved.remote.start || mirror.remote.end !== saved.remote.end) return 'overlap_mismatch';
  return '';
}

export function screenBoundaryPoint(edge, span, progress, screen) {
  if (!Object.hasOwn(oppositeEdge, edge)) return null;
  const extent = edge === 'TOP' || edge === 'BOTTOM' ? screen?.width : screen?.height;
  return boundaryPoint(span, progress, extent);
}

// Use post-rotation desktop units, as in EdgeSpan.PixelBounds.
export function boundaryPoint(span, progress, extent) {
  if (!validEdgeSpan(span) || !Number.isFinite(progress) || progress < 0 || progress > 100) return null;
  const percent = span.start + (span.end - span.start) * progress / 100;
  if (!Number.isInteger(extent) || extent < 3 || extent > 65536) return { percent };
  const pixel = p => Math.round(Math.round(p * 65535 / 100) * (extent - 1) / 65535);
  const lo = pixel(span.start), hi = pixel(span.end);
  if (lo >= hi) return null;
  return { percent, position: lo + Math.round((hi - lo) * progress / 100) };
}
