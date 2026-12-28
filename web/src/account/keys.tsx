'use client'
import { ACCOUNT_MESSAGES } from '@/i18n/account'
import { useMessages, useSharedI18n } from '@/i18n/use-i18n'
import { now } from '@/lib/api'
import { currentLocale } from '@/lib/browser'
import { loginCommand } from '@/lib/commands'
import { ago, num, span, stamp, time } from '@/lib/format'
import { scopesOf } from '@/lib/meaning'
import type { Key } from '@/lib/types'
import { Blank, Command, Field, On, Pending, Points, Stale, Table, Title, typed } from '@/hub/pieces'
import { ask, call, dismiss, done, load, useMe, useSlot } from '@/hub/store'

export const KEYS = '/api/v1/keys'

function Secret({ text, enrols }: { text: string; enrols: boolean }) {
  const { t } = useMessages(ACCOUNT_MESSAGES)
  return (
    <div>
      <h2 id="dlgT">{t.secretCreatedTitle}</h2>
      <div className="note warn">
        <b>{t.secretSaveWarningTitle}</b>
        {t.secretSaveWarningBody}
      </div>
      <Command text={text} label={t.secretCopyLabel} focus />
      {enrols ? (
        <p className="dim">
          {t.secretEnrollHintBefore}
          <code>{loginCommand(location.origin)}</code>
          {t.secretEnrollHintAfter}
        </p>
      ) : (
        <p className="dim">
          {t.secretApiHintBefore}
          <code>{t.secretApiHintCode}</code>
          {t.secretApiHintAfter}
        </p>
      )}
      <div className="foot">
        <button type="button" className="primary" onClick={() => dismiss()}>
          {t.secretDoneBtn}
        </button>
      </div>
    </div>
  )
}

function createKey() {
  const locale = currentLocale()
  const m = ACCOUNT_MESSAGES[locale]
  const scopesMap = scopesOf(locale)
  ask({
    title: m.dlgCreateKeyTitle,
    body: (
      <>
        <Field label={m.keysColName} note={m.dlgCreateKeyNameNote} />
        <fieldset className="f">
          <legend>{m.dlgCreateKeyScopesLegend}</legend>
          {Object.entries(scopesMap).map(([k, [name, note]]) => (
            <label className="check" key={k}>
              <input type="checkbox" name="scope" value={k} defaultChecked={k === 'enroll'} />
              <span>
                {locale === 'en' ? `${name} (${k})` : `${name}（${k}）`}
                <small>{note}</small>
              </span>
            </label>
          ))}
          <small>{m.dlgCreateKeyScopesNote}</small>
        </fieldset>
        <label className="f">
          {m.dlgCreateKeyTtlLabel}
          <small>{m.dlgCreateKeyTtlNote}</small>
          <select name="ttl" defaultValue={86400}>
            {m.ttlOptions.map(([seconds, text]) => (
              <option key={seconds} value={seconds}>
                {text}
              </option>
            ))}
          </select>
        </label>
      </>
    ),
    yes: m.dlgCreateKeyYes,
    tone: 'primary',
    submit: async (f) => {
      const scopes = f.getAll('scope').map(String)
      if (!scopes.length) throw new Error(ACCOUNT_MESSAGES[currentLocale()].dlgCreateKeyNoScopesErr)
      const { secret } = await call<{ secret: string }>('POST', KEYS, { name: typed(f), ttl: Number(f.get('ttl')), scopes })
      void load(KEYS)
      return <Secret text={secret} enrols={scopes.includes('enroll')} />
    },
  })
}

function dropKey(k: Key) {
  const m = ACCOUNT_MESSAGES[currentLocale()]
  ask({
    title: m.dlgDropKeyTitle(k.name),
    body: <Points of={m.dlgDropKeyPoints} />,
    yes: m.revokeKeyBtn,
    tone: 'danger',
    submit: async () => {
      await call('DELETE', KEYS + '/' + encodeURIComponent(k.id))
      await done(ACCOUNT_MESSAGES[currentLocale()].toastKeyRevoked, KEYS)
    },
  })
}

function Until({ k }: { k: Key }) {
  const { locale, t } = useMessages(ACCOUNT_MESSAGES)
  const end = stamp(k.expires)
  if (!end) return t.keysNeverExpires
  const left = (end - now()) / 1000
  if (left <= 0) return <On tone="off">{t.keysExpired}</On>
  return (
    <>
      {time(end)}
      <small>{t.keysExpiresIn(span(left, locale))}</small>
    </>
  )
}

export function KeysView() {
  const { locale, t } = useMessages(ACCOUNT_MESSAGES)
  const { t: shared } = useSharedI18n()
  const { data } = useSlot<{ keys: Key[] }>(KEYS)
  const max = useMe().limits.keys
  const scopesMap = scopesOf(locale)
  const sep = locale === 'en' ? ', ' : '、'

  if (!data)
    return (
      <div>
        <Title>{t.titles.keys}</Title>
        <Pending path={KEYS} />
      </div>
    )
  const keys = data.keys
  const full = keys.length >= max
  const make = (
    <button type="button" className="primary" disabled={full} onClick={createKey}>
      {t.keysCreateBtn}
    </button>
  )
  return (
    <div>
      <Title
        sub={
          <>
            {t.keysSubBefore}
            <a href="/setup.md">{t.keysSubLink}</a>
            {t.keysSubAfter}
          </>
        }
        acts={keys.length > 0 && make}
      >
        {t.titles.keys}
      </Title>
      <Stale paths={[KEYS]} />
      {full && <p className="note">{t.keysLimitReached(keys.length)}</p>}
      {keys.length ? (
        <div className="card">
          <Table
            name="keys"
            heads={[t.keysColName, t.keysColScopes, t.keysColExpiry, t.keysColLastUsed, t.keysColActions]}
            rows={keys.map((k) => ({
              key: k.id,
              cells: [
                <>
                  {k.name}
                  <small className="mono">{k.prefix}_…</small>
                </>,
                k.scopes.map((x) => scopesMap[x]?.[0] ?? x).join(sep),
                <Until key="until" k={k} />,
                stamp(k.used) ? (
                  <>
                    {ago(k.used, now(), locale)}
                    <small>{t.keysUsedTimes(num(k.usedCount, locale))}</small>
                  </>
                ) : (
                  t.keysNeverUsed
                ),
                <button
                  key="drop"
                  type="button"
                  className="sm risky"
                  aria-label={t.keysRevokeAria(k.name)}
                  onClick={() => dropKey(k)}
                >
                  {shared.common.revoke}
                </button>,
              ],
            }))}
          />
          <p className="dim pad">{t.keysCountSummary(keys.length, max)}</p>
        </div>
      ) : (
        <Blank title={t.keysEmptyTitle} text={t.keysEmptyBody}>
          {make}
        </Blank>
      )}
    </div>
  )
}
