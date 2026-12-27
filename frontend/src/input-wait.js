// The agent reports inclusive histogram ceilings. Zero is never a duration.
export function waitLabel(value) {
  if (value === -1) return '> 100 ms';
  return Number.isInteger(value) && value > 0 && value <= 100000
    ? '≤ ' + value / 1000 + ' ms' : '—';
}
