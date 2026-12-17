const fields = ['devices', 'conflicts', 'missing', 'review'];

export function migrationSummary(value, t) {
  if (!['checked', 'review_required'].includes(value?.code) ||
      typeof value.outdated !== 'boolean' ||
      !fields.every(key => Number.isSafeInteger(value[key]) && value[key] >= 0)) {
    return t('diag_unavailable');
  }
  const summary = fields.reduce((text, key) => text.replace('{' + key + '}', String(value[key])), t('migration_summary'));
  return value.outdated ? summary + ' ' + t('migration_outdated') : summary;
}
