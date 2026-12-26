// Localized names for audit log actions. Loaded exclusively by /admin.
import { OPERATOR_MESSAGES } from '@/i18n/operator'
import { DEFAULT_LOCALE, type Locale } from '@/lib/locale'

export function auditActionOf(action: string, locale: Locale = DEFAULT_LOCALE): string | null {
  const table = OPERATOR_MESSAGES[locale].auditActions
  return Object.hasOwn(table, action) ? (table[action] ?? null) : null
}
