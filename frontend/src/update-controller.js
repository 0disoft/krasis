// Keep a delayed observation from overwriting an explicit retry.
export function createReplacementController({ bridge, active, view }) {
  let epoch = 0;
  return {
    async refresh() {
      if (!bridge() || !active() || view.busy) return;
      const start = epoch;
      const next = await bridge().status();
      if (active() && epoch === start) view.value = next;
    },
    async retry() {
      if (!bridge() || !active() || view.busy || !view.value.canRetry) return;
      view.busy = true;
      ++epoch;
      try {
        const next = await bridge().retry();
        if (active()) view.value = next;
      } finally { if (active()) view.busy = false; }
    },
  };
}
