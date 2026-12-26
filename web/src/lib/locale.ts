// Supported UI locales and pure locale helpers.
export type Locale = 'zh' | 'en'

export const DEFAULT_LOCALE: Locale = 'zh'
export const LOCALES: readonly Locale[] = ['zh', 'en']

/** Parses a stored preference or BCP 47 language tag into a supported locale. */
export function normalizeLocale(v: string | null | undefined): Locale | null {
  if (!v) return null
  const lower = v.trim().toLowerCase()
  if (lower === 'en' || lower.startsWith('en-') || lower.startsWith('en_')) return 'en'
  if (lower === 'zh' || lower.startsWith('zh-') || lower.startsWith('zh_')) return 'zh'
  return null
}

/** Value for the HTML lang attribute. */
export const htmlLang = (locale: Locale): string => (locale === 'en' ? 'en' : 'zh-CN')

/** Value for Intl / toLocaleString formatting. */
export const intlLocale = (locale: Locale): string => (locale === 'en' ? 'en-US' : 'zh-CN')

/** Human label of each language, written in its own script. */
export const LOCALE_LABEL: Record<Locale, string> = {
  zh: '简体中文',
  en: 'English',
}
