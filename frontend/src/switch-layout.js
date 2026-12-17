export const edges = { LEFT:'left', RIGHT:'right', TOP:'above', BOTTOM:'below' };

export function canMove(layout, other, edge) {
  return layout?.code === 'ok' && Object.hasOwn(edges,edge) &&
    layout.edge !== edge && other?.edge !== edge &&
    (!['TOP','BOTTOM'].includes(edge) || layout.verticalAvailable === true);
}

export function validPair(ids, layouts, peers) {
  return [2,3].includes(ids.length) && new Set(ids).size === ids.length &&
    ids.every(id => id && peers.some(p => p.fingerprint === id) &&
      layouts[id]?.code === 'ok' && Object.hasOwn(edges, layouts[id].edge)) &&
    new Set(ids.map(id => layouts[id].edge)).size === ids.length;
}

export function shortcutTarget(target, peers, bindings) {
  if (!bindings || !Object.keys(bindings).length) return null;
  if (target === 'LOCAL') return target;
  if (!Object.values(bindings).includes(target)) return null;
  return peers.find(p => p.fingerprint === target && p.online && !p.inputConnected) ?? null;
}

// Manual routes may share an edge; implicit boundary switching still requires
// distinct configured edges. No alias or position can authorize input.
export function manualRoutes(peers, layouts, bindings) {
  const seen = new Set();
  const routes = [];
  for (const peer of peers) {
    const id = peer.fingerprint;
    if (!id || seen.has(id)) continue;
    seen.add(id);
    const layout = layouts[id];
    const edge = layout?.code === 'ok' && Object.hasOwn(edges, layout.edge) ? layout.edge : '';
    const key = Object.entries(bindings ?? {}).find(([digit, target]) => /^[1-9]$/.test(digit) && target === id)?.[0];
    routes.push({peer, edge, key, selectable: !!edge && peer.online === true && !peer.inputConnected});
  }
  return routes;
}
