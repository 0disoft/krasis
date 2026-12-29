// A summary cannot replace the last detailed history. Opening the dialog
// during a summary read schedules one follow-up with the current scope.
export function createFileController({ bridge, active, detailed, hasPeers, view }) {
  let epoch = 0, pending = false, again = false;
  function merge(transfers, history) {
    const old = view.result.transfers;
    return history ? transfers : {...transfers, history:old.history, historyUnavailable:old.historyUnavailable};
  }
  async function refresh(force = false) {
    if (!active() || !bridge() || view.busy || (!detailed() && !hasPeers())) return;
    if (pending) { if (force) again = true; return; }
    pending = true;
    const start = epoch, history = detailed();
    try {
      const result = await bridge().status(history);
      if (!active() || view.busy || start !== epoch) return;
      view.unavailable = result?.code !== 'ok';
      if (!view.unavailable) view.result = {code:view.result.code, transfers:merge(result.transfers ?? {}, history)};
    } catch {
      if (active() && !view.busy && start === epoch) view.unavailable = true;
    } finally {
      pending = false;
      if (again) { again = false; await refresh(); }
    }
  }
  async function run(action, peer, id) {
    const folder = action === 'batchFolder';
    if (!active() || !bridge() || view.busy) return folder ? {code:'busy'} : undefined;
    view.busy = action;
    ++epoch;
    try {
      const result = await bridge()[action](peer,id);
      if (folder) return result;
      if (!active()) return;
      const old = view.result.transfers, next = result?.transfers;
      // A cancelled or failed native picker serializes zero-value transfers as {}.
      const code = result?.code ?? 'unavailable';
      const noSnapshot = !next || ((code === 'cancelled' || code === 'unavailable') && !Object.keys(next).length);
      view.result = {code, transfers:noSnapshot ? old : merge({
        ...next, batch:next.batch ?? old.batch, queue:next.queue ?? old.queue,
      }, false)};
      if (action === 'retrySelected') return {code:result?.code, skipped:result?.skipped};
      return result?.code;
    } catch {
      if (folder) return {code:'unavailable'};
      if (active()) view.result = {...view.result, code:'unavailable'};
    } finally {
      if (active()) { view.busy = ''; void refresh(true); }
    }
  }
  return {refresh, run, pickFolder:(peer,id) => run('batchFolder',peer,id)};
}
