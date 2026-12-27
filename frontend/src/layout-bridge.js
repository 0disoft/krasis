import { edgeLabels } from './screen-edges.js';
import { readBoundary } from './boundary-check.js';
import { validOverlap } from './edge-overlap.js';

const fp = /^[a-f0-9]{64}$/i;
const edges = new Set(Object.keys(edgeLabels));
const rearms = new Set([32, 64, 128]);
const codes = new Set(['ok', 'unavailable', 'unconfigured', 'invalid_peer', 'not_local', 'rejected', 'vertical_layout_unavailable', 'overlap_unavailable']);

function empty(code) {
  return {code};
}

export function createLayoutBridge(binding) {
  if (!binding || ['LayoutStatus', 'LayoutSet', 'LayoutRearm'].some(name => typeof binding[name] !== 'function')) {
    throw new Error('bridge_unavailable');
  }
  async function call(method, args) {
    try {
      const value = await binding[method](...args);
      if (!value || !codes.has(value.code)) return empty('unavailable');
      if (value.code === 'unconfigured') return {edge:'RIGHT', rearm:32, code:'unconfigured'};
      if (value.code !== 'ok') return empty(value.code);
      if (!edges.has(value.edge) || !rearms.has(value.rearm) || (['TOP','BOTTOM'].includes(value.edge) && value.verticalAvailable !== true)) return empty('unavailable');
      const boundary = method === 'LayoutStatus' && readBoundary(value.boundary);
      return { ...(boundary ? {boundary} : {}), edge:value.edge, rearm:value.rearm, code:'ok', ...(value.verticalAvailable === true ? {verticalAvailable:true} : {}),
        ...(value.overlapAvailable === true && typeof binding.LayoutOverlap === 'function' ? {overlapAvailable:true} : {}),
        ...(validOverlap(value.overlap) ? {overlap:value.overlap} : {})};
    } catch {
      return empty('unavailable');
    }
  }
  return Object.freeze({
    status: fingerprint => fp.test(fingerprint) ? call('LayoutStatus', [fingerprint]) : Promise.resolve(empty('invalid_peer')),
    set: (fingerprint, edge) => {
      if (!fp.test(fingerprint) || !edges.has(edge)) return Promise.resolve(empty('invalid_peer'));
      return call('LayoutSet', [fingerprint, edge]);
    },
    overlap: (fingerprint, value) => {
      if (!fp.test(fingerprint) || (value !== null && !validOverlap(value))) return Promise.resolve(empty('invalid_peer'));
      if (typeof binding.LayoutOverlap !== 'function') return Promise.resolve(empty('overlap_unavailable'));
      return call('LayoutOverlap', value === null ? [fingerprint, 0, 0, 0, 0] :
        [fingerprint, value.local.start, value.local.end, value.remote.start, value.remote.end]);
    },
    rearm: (fingerprint, distance) => {
      if (!fp.test(fingerprint) || !rearms.has(distance)) return Promise.resolve(empty('invalid_peer'));
      return call('LayoutRearm', [fingerprint, distance]);
    },
  });
}
