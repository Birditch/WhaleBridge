// Localized names for audit log actions. Loaded exclusively by /admin.
import { OPERATOR_MESSAGES } from '@/i18n/operator'
import { size } from '@/lib/format'
import { DEFAULT_LOCALE, type Locale } from '@/lib/locale'

export function auditActionOf(action: string, locale: Locale = DEFAULT_LOCALE): string | null {
  const table = OPERATOR_MESSAGES[locale].auditActions
  return Object.hasOwn(table, action) ? (table[action] ?? null) : null
}

/** What an entry is about. One about an account begins with its number, and goes by its name here. */
export function auditSubject(e: { action: string; subject: string }, who: (id: number) => string): string {
  if (!e.action.startsWith('user.')) return e.subject
  const [id, more] = e.subject.split(' ')
  return who(Number(id)) + (e.action === 'user.pack' && more ? ' · ' + size(Number(more)) : '')
}
