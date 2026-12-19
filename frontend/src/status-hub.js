// One hub per workspace. The workspace clock drives every mounted panel.
// Keys include the peer for peer-specific reads. No mutation is cached.
export const statusContext = Symbol('workspace status');
export function createStatusHub(now = () => performance.now()) {
  const streams = new Map();
  function refresh(stream, force = false) {
    if (stream.pending || !stream.listeners.size) return;
    const interval = Math.min(...Array.from(stream.listeners, l => l.interval()));
    if (!force && now() - stream.started < interval) return;
    stream.started = now();
    const epoch = stream.epoch;
    const owner = stream.listeners.values().next().value;
    stream.pending = Promise.resolve().then(() => {
      if (!stream.listeners.has(owner)) { stream.again = true; return; }
      return owner.read();
    }).then(value => {
      if (epoch !== stream.epoch || value === undefined) return;
      stream.snapshot = { value, at: now() };
      for (const listener of stream.listeners) listener.apply?.(value);
    }).catch(() => {
      // Keep the last successful snapshot. One failed bridge never stops the clock.
      if (epoch === stream.epoch) for (const listener of stream.listeners) listener.failed?.();
    }).finally(() => {
      stream.pending = null;
      if (stream.again) {
        stream.again = false;
        refresh(stream, true);
      }
    });
    return stream.pending;
  }
  return {
    subscribe(key, listener) {
      const stream = streams.get(key) ?? {listeners:new Set(), started:-Infinity, epoch:0};
      streams.set(key, stream);
      stream.listeners.add(listener);
      if (stream.snapshot && now() - stream.snapshot.at < listener.interval()) {
        listener.apply?.(stream.snapshot.value);
      } else refresh(stream, true);
      return () => {
        stream.listeners.delete(listener);
        if (!stream.listeners.size && streams.get(key) === stream) streams.delete(key);
      };
    },
    invalidate(key) {
      const stream = streams.get(key);
      if (!stream) return;
      stream.snapshot = null;
      ++stream.epoch;
      if (stream.pending) stream.again = true;
      else return refresh(stream, true);
    },
    tick(force) {
      for (const stream of streams.values()) refresh(stream, force);
    },
    dispose() {
      for (const stream of streams.values()) stream.listeners.clear();
      streams.clear();
    },
  };
}
