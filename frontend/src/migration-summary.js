const fields = ['devices', 'conflicts', 'missing', 'review'];

export function migrationSummary(value, t) {
  if (!['checked', 'review_required'].includes(value?.code) ||
      typeof value.outdated !== 'boolean' ||
      !fields.every(key => Number.isSafeInteger(value[key]) && value[key] >= 0)) {
    return t('diag_unavailable');
  }
  let summary = fields.reduce((text, key) => text.replace('{' + key + '}', String(value[key])), t('migration_summary'));
  const c = value.comparison;
  if (c !== undefined) {
    const metrics = ['routes','mismatches','invalid'];
    if (!metrics.every(key => Number.isSafeInteger(c?.[key]) && c[key] >= 0) ||
        c.mismatches > c.routes) return t('diag_unavailable');
    summary += ' ' + metrics.reduce((text,key) => text.replace('{'+key+'}', String(c[key])), t('route_comparison'));
  }
  return value.outdated ? summary + ' ' + t('migration_outdated') : summary;
}
