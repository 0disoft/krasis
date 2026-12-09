export function groupDevices(peers, assignments, locale) {
  const byName = new Map();
  for (const peer of peers) {
    const name = assignments?.[peer.fingerprint] ?? '';
    if (!byName.has(name)) byName.set(name, []);
    byName.get(name).push(peer);
  }
  return [...byName].sort(([a], [b]) => {
    if (!a) return 1;
    if (!b) return -1;
    return a.localeCompare(b, locale);
  });
}
