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
        view.value = value;
        if (action === 'collect' || action === 'status' && value.collection) {
          view.notice = 'diag_' + diagnosticNoticeCode(value);
          if (action === 'collect') view.folderFailed = false;
        }
      } finally { if (active()) view.acting = false; }
    }, background);
  };
}
