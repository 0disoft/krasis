import { createOperationGate } from './operation-gate.js';
import { diagnosticNoticeCode } from './diagnostics-bridge.js';

export function createDiagnosticsController({ bridge, active, view }) {
  const operation = createOperationGate(value => { if (active()) view.busy = value; });
  return async function run(action, background = false) {
    if (!bridge() || view.busy || !active()) return;
    await operation(async () => {
      if (!active()) return;
      view.acting = action !== 'status';
      try {
        const value = await bridge()[action]();
        if (!active()) return;
        if (action === 'open') {
          view.folderFailed = value.code !== 'ok';
          return;
        }
        if (action === 'status' && !value.collection && view.value?.collection) {
          // A failed read cannot establish that an in-flight collection ended.
          // Keep polling it even if the diagnostics dialog closes.
          if (value.code !== 'ok' && ['SAVING', 'PENDING'].includes(view.value.collection.state)) {
            view.notice = 'diag_' + value.code;
            return;
          }
          view.notice = '';
        }
        view.value = value;
        if (action === 'collect' || action === 'status' && value.collection) {
          view.notice = 'diag_' + diagnosticNoticeCode(value);
          if (action === 'collect') view.folderFailed = false;
        }
      } finally { if (active()) view.acting = false; }
    }, background);
  };
}
