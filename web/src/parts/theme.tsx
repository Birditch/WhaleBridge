'use client'
import { useSharedI18n } from '@/i18n/use-i18n'
import { setTheme, useTheme } from '@/lib/browser'
import { LOCALE_LABEL, LOCALES } from '@/lib/locale'
import { MonitorIcon, MoonIcon, SunIcon } from './icons'

/** Compact segmented language toggle for the header bar. */
export function LangToggle() {
  const { locale, t, setLocale } = useSharedI18n()
  return (
    <div className="lang-switch" role="group" aria-label={t.common.langLabel}>
      {LOCALES.map((code) => (
        <button
          key={code}
          type="button"
          aria-pressed={locale === code}
          aria-label={LOCALE_LABEL[code]}
          onClick={() => setLocale(code)}
        >
          {code === 'zh' ? '中文' : 'EN'}
        </button>
      ))}
    </div>
  )
}

/** Compact one-click theme cycler for the header bar (system -> light -> dark). */
export function ThemeToggle() {
  const { t } = useSharedI18n()
  const theme = useTheme()
  const next = theme === '' ? 'light' : theme === 'light' ? 'dark' : ''
  const label =
    theme === 'light'
      ? `${t.common.themeLabel}: ${t.common.themeLight}`
      : theme === 'dark'
        ? `${t.common.themeLabel}: ${t.common.themeDark}`
        : `${t.common.themeLabel}: ${t.common.themeSystem}`
  return (
    <button
      type="button"
      className="theme-btn"
      aria-label={label}
      title={label}
      onClick={() => setTheme(next)}
    >
      {theme === 'light' ? <SunIcon /> : theme === 'dark' ? <MoonIcon /> : <MonitorIcon />}
    </button>
  )
}
