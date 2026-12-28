'use client'
// Whose is it: an address, a device or a name, and the way to the account and the device it belongs to.
import { useState, type FormEvent } from 'react'
import { OPERATOR_MESSAGES } from '@/i18n/operator'
import { useMessages, useSharedI18n } from '@/i18n/use-i18n'
import { messageOf } from '@/lib/api'
import { modeOf, protoOf } from '@/lib/meaning'
import { toAccount, toDevice } from '@/lib/routes'
import { call } from '@/hub/store'
import { SearchIcon, XIcon } from '@/parts/icons'
import { LOOKUP } from './data'

interface Match {
  what: 'service' | 'device' | 'account'
  account: { id: number; login: string; name: string }
  device: { id: string; name: string } | null
  service: { id: string; name: string; proto: string; mode: string } | null
}

/**
 * What is typed here may be an address that lets in whoever has it. It stays in
 * the field and goes into the body of the one question: not into an address,
 * the store or what the browser remembers of forms.
 */
export function Lookup() {
  const { locale, t } = useMessages(OPERATOR_MESSAGES)
  const { t: shared } = useSharedI18n()
  const [busy, setBusy] = useState(false)
  const [found, setFound] = useState<Match[] | null>(null)
  const [error, setError] = useState('')
  const [q, setQ] = useState('')

  const look = async (e: FormEvent) => {
    e.preventDefault()
    if (busy || !q.trim()) return
    setBusy(true)
    setError('')
    setFound(null)
    try {
      setFound((await call<{ matches: Match[] }>('POST', LOOKUP, { q: q.trim() })).matches)
    } catch (e) {
      setError(messageOf(e))
    } finally {
      setBusy(false)
    }
  }

  return (
    <form className="card pad lookup" onSubmit={look} autoComplete="off">
      <h2>{t.lookupTitle}</h2>
      <div className="ask">
        <input
          type="text"
          name="lookup"
          value={q}
          onChange={(e) => {
            setQ(e.target.value)
            setFound(null)
            setError('')
          }}
          placeholder={t.lookupPlaceholder}
          aria-label={t.lookupPlaceholder}
          aria-describedby="lookup-note"
          autoComplete="off"
          autoCapitalize="off"
          spellCheck={false}
          maxLength={300}
        />
        {q && (
          <button
            type="button"
            className="ghost icon"
            aria-label={shared.common.clear}
            onClick={() => {
              setQ('')
              setFound(null)
              setError('')
            }}
          >
            <XIcon className="icon-xs" />
          </button>
        )}
        <button type="submit" className="primary" disabled={busy || !q.trim()}>
          <SearchIcon className="icon-xs" />
          <span>{t.lookupBtn}</span>
        </button>
      </div>
      <small id="lookup-note">{t.lookupNote}</small>
      <div role="status">
        {error && <p className="note err">{error}</p>}
        {found?.length === 0 && <p>{t.lookupNothing}</p>}
        {found && found.length > 0 && (
          <ul>
            {found.map((m) => {
              const [kind, pillClass, name, more] =
                m.what === 'service' && m.service
                  ? [t.lookupService, 'pill acc', m.service.name, `${protoOf(m.service.proto)} · ${modeOf(m.service.mode, locale)[0]}`]
                  : m.what === 'device'
                    ? [t.lookupDevice, 'pill ok', null, '']
                    : [t.lookupAccount, 'pill', null, '']
              return (
                <li key={m.what + (m.service?.id ?? m.device?.id ?? m.account.id)}>
                  <span className={pillClass}>{kind}</span>
                  {name && <b>{name}</b>}
                  {more && <span className="dim">{more}</span>}
                  {m.device && (
                    <span>
                      {m.what === 'service' && t.lookupOn} <a href={toDevice(m.device.id)}>{m.device.name}</a>
                    </span>
                  )}
                  <span>
                    {m.what !== 'account' && t.lookupOf}{' '}
                    <a href={toAccount(m.account.id)}>{m.account.login || 'ID ' + m.account.id}</a>
                    {m.what === 'account' && m.account.name !== m.account.login && <span className="dim"> {m.account.name}</span>}
                  </span>
                </li>
              )
            })}
          </ul>
        )}
      </div>
    </form>
  )
}
