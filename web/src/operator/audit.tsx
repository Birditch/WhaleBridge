// What the audit log says, in words, with ways to what it is about. Loaded exclusively by /admin.
import { OPERATOR_MESSAGES } from '@/i18n/operator'
import { aboutOf } from '@/lib/audit'
import { size } from '@/lib/format'
import { DEFAULT_LOCALE, type Locale } from '@/lib/locale'
import { toAccount, toDevice } from '@/lib/routes'
import type { Device } from '@/lib/types'

export function auditActionOf(action: string, locale: Locale = DEFAULT_LOCALE): string | null {
  const table = OPERATOR_MESSAGES[locale].auditActions
  return Object.hasOwn(table, action) ? (table[action] ?? null) : null
}

/** What an entry is about, as text. An account goes by its name. */
export function auditSubject(e: { action: string; subject: string }, who: (id: number) => string): string {
  const a = aboutOf(e.action, e.subject)
  return a.what === 'account' ? who(a.id) + (a.bytes ? ' · ' + size(a.bytes) : '') : a.what === 'text' ? a.text : a.id
}

/** The same, leading to the page of the account or the device. Of what is gone only the number is left. */
export function Subject({ e, who, devices = [] }: {
  e: { action: string; subject: string }
  who: (id: number) => string
  devices?: Device[]
}) {
  const a = aboutOf(e.action, e.subject)
  if (a.what === 'account')
    return (
      <>
        <a href={toAccount(a.id)}>{who(a.id)}</a>
        {a.bytes && ' · ' + size(a.bytes)}
      </>
    )
  if (a.what === 'device') {
    const d = devices.find((d) => d.id === a.id)
    return <a href={toDevice(a.id)}>{d ? d.name : <code>{a.id}</code>}</a>
  }
  if (a.what === 'service') {
    const d = devices.find((d) => d.services.some((s) => s.id === a.id))
    const s = d?.services.find((s) => s.id === a.id)
    return d && s ? (
      <>
        {s.name}
        <small>
          <a href={toDevice(d.id)}>{d.name}</a>
        </small>
      </>
    ) : (
      <code>{a.id}</code>
    )
  }
  return a.text ? <code>{a.text}</code> : '–'
}
