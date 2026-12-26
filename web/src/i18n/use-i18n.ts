'use client'
// Route-scoped i18n hooks. Each page imports only its own dictionary so /app, /,
// /link, and /404 never bundle operator/admin copy.
import { setLocale, useLocale } from '@/lib/browser'
import type { Locale } from '@/lib/locale'
import { SHARED_MESSAGES, type SharedMessages } from './shared'

export function useMessages<T>(dict: Record<Locale, T>): { locale: Locale; t: T; setLocale: (next: Locale) => void } {
  const locale = useLocale()
  return { locale, t: dict[locale], setLocale }
}

export function useSharedI18n(): { locale: Locale; t: SharedMessages; setLocale: (next: Locale) => void } {
  return useMessages(SHARED_MESSAGES)
}
