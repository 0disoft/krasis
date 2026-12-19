export function largeSupport(online, report, t) {
  if (online && report?.schema === 'krasis.features/v1') {
    if (report.files === 'local_update' || report.files === 'peer_update') return t('feature_'+report.files);
    if (report.files === 'supported' && typeof report.large === 'boolean') return t(report.large ? 'cap_yes' : 'cap_no');
  }
  return t('ws_unknown');
}
