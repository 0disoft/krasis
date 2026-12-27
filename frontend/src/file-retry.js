// Each destination has a different manifest. Rotation only changes the order.
export function retryGroups(queue, peers) {
  if (!queue?.others?.length) return [];
  const devices = new Map(peers.map(p => [p.fingerprint,p]));
  return [queue,...queue.others].flatMap(group => {
    const device = devices.get(group.peer);
    const counts = new Map();
    for (const file of group.items) counts.set(file.name, (counts.get(file.name) ?? 0) + 1);
    const items = group.items.filter(item => !item.folder && ['FAILED','EXPIRED'].includes(item.state))
      .map(item => ({
        key:[group.id,group.peer,item.id].join(':'),
        target:{queue:group.id,peer:group.peer,id:item.id},
        ambiguous:counts.get(item.name)>1, name:item.name, bytes:item.bytes, state:item.state, code:item.code,
      }));
    return items.length ? [{peer:group.peer,alias:device?.alias,eligible:device?.deviceFiles === true,items}] : [];
  });
}

export function selectedRetries(groups, selected) {
  const keys = new Set(selected);
  return groups.flatMap(group => group.eligible
    ? group.items.filter(item => !item.ambiguous && keys.has(item.key)).map(item => item.target) : []);
}
