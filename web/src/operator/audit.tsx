// What the audit log says, in words, with ways to what it is about. Loaded exclusively by /admin.
import { OPERATOR_MESSAGES } from '@/i18n/operator'
import { useMessages } from '@/i18n/use-i18n'
import { aboutOf } from '@/lib/audit'
import { num, size } from '@/lib/format'
import { DEFAULT_LOCALE, type Locale } from '@/lib/locale'
import { toAccount, toDevice } from '@/lib/routes'
import type { Device } from '@/lib/types'

export function auditActionOf(action: string, locale: Locale = DEFAULT_LOCALE): string | null {
  const table = OPERATOR_MESSAGES[locale].auditActions
  return Object.hasOwn(table, action) ? (table[action] ?? null) : null
}

/** A name, and under it the number it goes by in the records, which stays the same when the name changes. */
const Named = ({ name, id, href, more }: { name: string | undefined; id: string; href?: string; more?: string | undefined }) => {
  const shown = name || <code>{id}</code>
  return (
    <>
      {href ? <a href={href}>{shown}</a> : shown}
      {more && ' · ' + more}
      {name && <small className="mono">{id}</small>}
    </>
  )
}

/**
 * What an entry is about, leading to the page of the account or the device. It
 * goes by the name it had then. A record from before names were kept has none:
 * then the name it has now has to do, or the number.
 */
export function Subject({ e, who, devices = [] }: {
  e: { action: string; subject: string; name: string }
  who: (id: number) => string | undefined
  devices?: Device[]
}) {
  const { locale, t } = useMessages(OPERATOR_MESSAGES)
  const a = aboutOf(e.action, e.subject)
  switch (a.what) {
    case 'account':
      return (
        <Named
          name={e.name || who(a.id)}
          id={'ID ' + a.id}
          href={toAccount(a.id)}
          more={a.bytes ? size(a.bytes) : a.devices ? t.auditExtraDevices(num(a.devices, locale)) : undefined}
        />
      )
    case 'device':
      return <Named name={e.name || devices.find((d) => d.id === a.id)?.name} id={a.id} href={toDevice(a.id)} />
    case 'service': {
      const d = devices.find((d) => d.services.some((s) => s.id === a.id))
      const s = d?.services.find((s) => s.id === a.id)
      return <Named name={e.name || (d && s && `${d.name}/${s.name}`)} id={a.id} href={d && toDevice(d.id)} />
    }
    case 'text':
      return a.text ? <Named name={e.name} id={a.text} /> : '–'
  }
}
