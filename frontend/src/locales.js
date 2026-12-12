export const languageNames = Object.freeze({
  en: 'English',
  ko: '한국어',
  'zh-Hans': '简体中文',
  hi: 'हिन्दी',
  es: 'Español',
  fr: 'Français',
});

export function isLocale(value) {
  return typeof value === 'string' && Object.hasOwn(languageNames, value);
}

export function resolveLocale(saved, languages = []) {
  if (isLocale(saved)) return saved;
  for (const tag of languages) {
    if (typeof tag !== 'string') continue;
    const parts = tag.split(/[.@]/, 1)[0].trim().toLowerCase().split(/[-_]/);
    if (parts[0] === 'zh') {
      if (parts.length === 1 || ['hans', 'cn', 'sg'].includes(parts[1])) return 'zh-Hans';
    } else if (isLocale(parts[0])) return parts[0];
  }
  return 'en';
}
