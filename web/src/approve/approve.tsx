'use client'
// /link: a signed-in user verifies and approves or refuses a CLI device sign-in.
import { useEffect, useRef, useState, type ReactNode } from 'react'
import { APPROVE_MESSAGES } from '@/i18n/approve'
import { useMessages, useSharedI18n } from '@/i18n/use-i18n'
import { call, HubError, messageOf, now } from '@/lib/api'
import { currentLocale, reloadWhenRestored, useSearch, useTitle } from '@/lib/browser'
import { clockTime, stamp } from '@/lib/format'
import { above, same, tidy } from '@/lib/request'
import { signin } from '@/lib/routes'
import type { Me, Request } from '@/lib/types'
import { Brand } from '@/parts/brand'
import { Footer } from '@/parts/footer'
import { ArrowRightIcon, CheckCircleIcon, ClockIcon, GithubIcon, ShieldIcon, XCircleIcon } from '@/parts/icons'
import { LangToggle, ThemeToggle } from '@/parts/theme'

type State =
  | { at: 'reading' }
  | { at: 'signin' }
  | { at: 'expired'; why?: string }
  | { at: 'unreadable'; why: string }
  | { at: 'review'; request: Request; login: string; notice: string }
  | { at: 'approved'; name: string }
  | { at: 'refused' }

const CODE_FORMAT = /^[0-9A-HJKMNP-TV-Z]{4}-[0-9A-HJKMNP-TV-Z]{4}$/
const CODE_TTL_MS = 10 * 60 * 1000
const requestAt = (code: string) => '/api/v1/cli/request?code=' + encodeURIComponent(code)

const reason = (e: unknown) =>
  e instanceof HubError && !e.status ? APPROVE_MESSAGES[currentLocale()].networkErr : messageOf(e)

function formatInput(raw: string): string {
  const clean = raw.toUpperCase().replace(/[^0-9A-Z]/g, '').slice(0, 8)
  return clean.length > 4 ? clean.slice(0, 4) + '-' + clean.slice(4) : clean
}

function formatClock(ms: number): string {
  const sec = Math.max(0, Math.ceil(ms / 1000))
  const m = Math.floor(sec / 60)
  const s = sec % 60
  return `${String(m).padStart(2, '0')}:${String(s).padStart(2, '0')}`
}

async function lookUp(code: string, notice = ''): Promise<State> {
  try {
    const [request, me] = await Promise.all([call<Request>('GET', requestAt(code)), call<Me>('GET', '/api/v1/me')])
    return { at: 'review', request, login: me.login, notice: above(request, notice) }
  } catch (e) {
    const status = e instanceof HubError ? e.status : 0
    if (status === 401) return { at: 'signin' }
    if (status === 404) return { at: 'expired', why: notice || messageOf(e) }
    return { at: 'unreadable', why: reason(e) }
  }
}

function Stepper({ active }: { active: 1 | 2 | 3 }) {
  const { t } = useMessages(APPROVE_MESSAGES)
  const items = [
    [1, t.stepEnter],
    [2, t.stepReview],
    [3, t.stepDone],
  ] as const
  return (
    <ol className="stepper" aria-hidden="true">
      {items.map(([n, label]) => (
        <li key={n} data-state={n < active ? 'done' : n === active ? 'now' : 'todo'}>
          <span className="stepper-dot">{n}</span>
          <span>{label}</span>
        </li>
      ))}
    </ol>
  )
}

export function ApprovePage() {
  const { t } = useMessages(APPROVE_MESSAGES)
  const { t: shared } = useSharedI18n()
  return (
    <>
      <a className="skip" href="#main">
        {shared.common.skipToMain}
      </a>
      <header>
        <div className="wrap bar">
          <Brand />
          <div className="bar-tools">
            <LangToggle />
            <ThemeToggle />
          </div>
        </div>
      </header>
      <main id="main" tabIndex={-1}>
        <div className="card box">
          <Approve />
        </div>
      </main>
      <Footer>
        <span>{t.footerNote}</span>
      </Footer>
    </>
  )
}

export function Approve() {
  const { t } = useMessages(APPROVE_MESSAGES)
  const { t: shared } = useSharedI18n()
  const search = useSearch()
  useEffect(() => reloadWhenRestored(), [])
  if (search === null)
    return (
      <>
        <p role="status">{shared.common.loading}</p>
        <noscript>
          <p>{t.noscript}</p>
        </noscript>
      </>
    )
  const code = tidy(new URLSearchParams(search).get('code') || '')
  return CODE_FORMAT.test(code) ? <Decision code={code} /> : <Ask />
}

function Step({ title, stage, focus = true, children }: { title: string; stage: 1 | 2 | 3; focus?: boolean; children?: ReactNode }) {
  const { t: shared } = useSharedI18n()
  const head = useRef<HTMLHeadingElement>(null)
  useTitle(title + shared.brand.pageSuffix)
  useEffect(() => {
    if (focus) head.current?.focus()
  }, [focus])
  return (
    <>
      <Stepper active={stage} />
      <h1 tabIndex={-1} ref={head}>
        {title}
      </h1>
      {children}
    </>
  )
}

function Ask() {
  const { t } = useMessages(APPROVE_MESSAGES)
  const [val, setVal] = useState('')
  const [wrong, setWrong] = useState('')
  const input = useRef<HTMLInputElement>(null)
  useEffect(() => input.current?.focus(), [])
  return (
    <Step title={t.enterCodeTitle} stage={1} focus={false}>
      <p>
        {t.enterCodeLeadBefore}
        <code>whale login</code>
        {t.enterCodeLeadAfter}
      </p>
      <form
        noValidate
        onSubmit={(e) => {
          e.preventDefault()
          const code = tidy(val)
          if (CODE_FORMAT.test(code)) return location.assign('/link?code=' + encodeURIComponent(code))
          setWrong(t.codeInvalid)
          input.current?.focus()
        }}
      >
        <label className="field">
          {t.codeLabel}
          <input
            ref={input}
            name="code"
            value={val}
            onChange={(e) => {
              setVal(formatInput(e.target.value))
              if (wrong) setWrong('')
            }}
            placeholder="ABCD-EFGH"
            autoComplete="off"
            autoCapitalize="characters"
            spellCheck={false}
            maxLength={9}
            aria-describedby="err"
          />
        </label>
        <p className="wrong" role="alert" id="err">
          {wrong}
        </p>
        <div className="acts">
          <button className="primary">
            <span>{t.continueBtn}</span>
            <ArrowRightIcon className="icon-sm" />
          </button>
        </div>
      </form>
    </Step>
  )
}

function Decision({ code }: { code: string }) {
  const { t } = useMessages(APPROVE_MESSAGES)
  const { t: shared } = useSharedI18n()
  const [state, setState] = useState<State>({ at: 'reading' })

  useEffect(() => {
    let here = true
    void lookUp(code).then((s) => here && setState(s))
    return () => {
      here = false
    }
  }, [code])
  const again = async (notice?: string) => {
    setState({ at: 'reading' })
    setState(await lookUp(code, notice))
  }

  switch (state.at) {
    case 'reading':
      return <Step key="reading" stage={2} title={t.readingTitle} />
    case 'signin':
      return (
        <Step key="signin" stage={2} title={t.signInTitle}>
          <p>{t.signInLead}</p>
          <div className="acts">
            <a className="btn primary" href={signin('/link?code=' + encodeURIComponent(code))}>
              <GithubIcon className="icon-sm" />
              <span>{shared.frame.signInBtn}</span>
            </a>
          </div>
        </Step>
      )
    case 'expired':
      return (
        <Step key="expired" stage={1} title={t.expiredTitle}>
          <p role="alert">{state.why || t.expiredDefault}</p>
          <p className="dim">{t.expiredHint}</p>
          <div className="acts">
            <a className="btn primary" href="/link">
              {t.enterAnotherCode}
            </a>
          </div>
        </Step>
      )
    case 'unreadable':
      return (
        <Step key="unreadable" stage={2} title={t.unreadableTitle}>
          <p role="alert">{state.why}</p>
          <div className="acts">
            <button type="button" className="primary" onClick={() => void again()}>
              {shared.common.retry}
            </button>
          </div>
        </Step>
      )
    case 'approved':
      return (
        <Step key="approved" stage={3} title={t.approvedTitle}>
          <div className="result-hero ok">
            <CheckCircleIcon className="icon-md" />
            <p>{t.approvedBody(state.name)}</p>
          </div>
          <div className="acts">
            <a className="btn primary" href="/app">
              <span>{shared.plain.openConsole}</span>
              <ArrowRightIcon className="icon-sm" />
            </a>
          </div>
        </Step>
      )
    case 'refused':
      return (
        <Step key="refused" stage={3} title={t.refusedTitle}>
          <div className="result-hero">
            <XCircleIcon className="icon-md" />
            <p>{t.refusedBody}</p>
          </div>
          <div className="acts">
            <a className="btn" href="/app">
              {shared.plain.openConsole}
            </a>
          </div>
        </Step>
      )
    case 'review':
      return (
        <Review
          key={state.request.code + state.notice + JSON.stringify(state.request.place)}
          {...state}
          become={setState}
          again={again}
        />
      )
  }
}

function Row({ k, more, badge, action, children }: { k: string; more?: string; badge?: ReactNode; action?: ReactNode; children: string }) {
  const { t: shared } = useSharedI18n()
  return (
    <div>
      <dt>{k}</dt>
      <dd>
        <div className="row-val">
          <span>{children || shared.common.notProvided}</span>
          {badge}
          {action}
        </div>
        {more && <small>{more}</small>}
      </dd>
    </div>
  )
}

function Review({
  request: q,
  login,
  notice,
  become,
  again,
}: {
  request: Request
  login: string
  notice: string
  become: (next: State) => void
  again: (notice?: string) => Promise<void>
}) {
  const { locale, t } = useMessages(APPROVE_MESSAGES)
  const p = q.place
  const takes = !!p && p.kind !== 'new'
  const until = stamp(q.expires)
  const [sure, setSure] = useState(false)
  const [busy, setBusy] = useState(false)
  const [wrong, setWrong] = useState('')
  const [leftMs, setLeftMs] = useState(() => (until ? Math.max(0, until - now()) : 0))

  useEffect(() => {
    if (!until) return
    const tick = () => {
      const rem = Math.max(0, until - now())
      setLeftMs(rem)
      if (rem <= 0) become({ at: 'expired' })
    }
    tick()
    const id = setInterval(tick, 1000)
    return () => clearInterval(id)
  }, [until, become])

  async function switchAccount() {
    setBusy(true)
    setWrong('')
    try {
      await call('POST', '/auth/logout', {})
      location.replace(signin('/link?code=' + encodeURIComponent(q.code)))
    } catch (e) {
      if (e instanceof HubError && e.status === 401) {
        location.replace(signin('/link?code=' + encodeURIComponent(q.code)))
        return
      }
      setWrong(t.switchAccountFailed(messageOf(e)))
      setBusy(false)
    }
  }

  async function decide(allow: boolean) {
    setBusy(true)
    setWrong('')
    try {
      if (allow) {
        const latest = await call<Request>('GET', requestAt(q.code))
        if (!same(q, latest)) return become({ at: 'review', request: latest, login, notice: t.changedNotice })
      }
      await call('POST', '/api/v1/cli/approve', { code: q.code, allow, confirm: allow && takes, seen: allow ? p?.seen : undefined })
      become(allow && p ? { at: 'approved', name: p.name } : { at: 'refused' })
    } catch (e) {
      const { status, code } = e instanceof HubError ? e : { status: 0, code: '' }
      if (status === 401) become({ at: 'signin' })
      else if (status === 404) become({ at: 'expired', why: messageOf(e) })
      else if (status === 409) void again(code === 'confirm' || code === 'changed' ? t.changedNotice : messageOf(e))
      else {
        setWrong(reason(e))
        setBusy(false)
      }
    }
  }

  const urgent = leftMs > 0 && leftMs < 120_000

  return (
    <Step title={t.reviewTitle} stage={2}>
      {notice && (
        <div className="note warn" role="alert">
          {notice}
        </div>
      )}
      <div className="code">
        <small>{t.codeHeading}</small>
        <b>{q.code}</b>
        <small>{t.codeMustMatch}</small>
        {until > 0 && (
          <div className="code-ttl">
            <span className={urgent ? 'pill warn' : 'pill acc'}>
              <ClockIcon className="icon-xs" />
              <span>{t.countdownLeft(formatClock(leftMs))}</span>
            </span>
            <progress value={Math.min(CODE_TTL_MS, leftMs)} max={CODE_TTL_MS} data-tone={urgent ? 'warn' : undefined} aria-hidden="true" />
          </div>
        )}
      </div>
      <Outcome q={q} />
      <dl className="info">
        <Row
          k={t.rowAccount}
          action={
            <button type="button" className="switch-acct" disabled={busy} onClick={() => void switchAccount()}>
              {t.switchAccountBtn}
            </button>
          }
        >
          {login}
        </Row>
        <Row k={t.rowDeviceClaims}>{q.name}</Row>
        <Row k={t.rowSystem}>{q.platform}</Row>
        {q.version && <Row k={t.rowVersion}>{q.version}</Row>}
        <Row
          k={t.rowFrom}
          badge={
            <span className={q.same_origin ? 'pill ok' : 'pill warn'}>
              {q.same_origin ? t.originSamePill : t.originDiffPill}
            </span>
          }
          more={q.same_origin ? t.rowFromSame : t.rowFromDifferent}
        >
          {q.from}
        </Row>
        {until > 0 && <Row k={t.rowExpiresAt}>{clockTime(until, locale)}</Row>}
      </dl>
      {p && <p>{t.grantSummary}</p>}
      <div className="note warn phish">
        <ShieldIcon className="icon-sm" />
        <div>
          <b>{t.phishingTitle}</b>
          {t.phishingBody}
        </div>
      </div>
      {takes && (
        <label className="check">
          <input type="checkbox" checked={sure} disabled={busy} onChange={(e) => setSure(e.target.checked)} />
          <span>{p.kind === 'takeover' ? t.confirmTakeover(p.name) : t.confirmFill(p.name)}</span>
        </label>
      )}
      <p className="wrong" role="alert">
        {wrong}
      </p>
      <div className="acts">
        <button type="button" disabled={busy} onClick={() => void decide(false)}>
          {t.refuseBtn}
        </button>
        {p ? (
          <button
            type="button"
            className={p.kind === 'takeover' ? 'danger' : 'primary'}
            disabled={busy || (takes && !sure)}
            onClick={() => void decide(true)}
          >
            {p.kind === 'takeover'
              ? t.approveTakeoverBtn
              : p.kind === 'fill'
                ? t.approveFillBtn
                : t.approveNewBtn}
          </button>
        ) : (
          <button type="button" disabled={busy} onClick={() => void again()}>
            {t.recheckBtn}
          </button>
        )}
      </div>
    </Step>
  )
}

function Outcome({ q }: { q: Request }) {
  const { t } = useMessages(APPROVE_MESSAGES)
  const p = q.place
  if (!p)
    return (
      <div className="what" data-k="takeover">
        <h2>{t.outcomeBlockedTitle}</h2>
        <p role="alert">{q.blocked}</p>
      </div>
    )
  if (p.kind === 'new')
    return (
      <div className="what" data-k="new">
        <h2>{t.outcomeNewTitle(p.name)}</h2>
        {p.name !== q.name && <p>{t.outcomeRenamedNote(q.name, p.name)}</p>}
        <p className="dim">{t.outcomeNewSafe}</p>
      </div>
    )
  const list = p.services ?? []
  return (
    <div className="what" data-k={p.kind}>
      {p.kind === 'fill' ? (
        <>
          <h2>{t.outcomeFillTitle(p.name)}</h2>
          <p>{t.outcomeFillDesc}</p>
        </>
      ) : (
        <>
          <h2>{t.outcomeTakeoverTitle(p.name)}</h2>
          <p>{p.online ? t.outcomeTakeoverOnline : t.outcomeTakeoverOffline}</p>
        </>
      )}
      {list.length ? (
        <>
          <p>{t.outcomeServicesLead(list.length)}</p>
          <ul aria-label={t.outcomeServicesAria}>
            {list.map((s) => (
              <li key={s}>{s}</li>
            ))}
          </ul>
          <p className="dim">{t.outcomeServicesNote}</p>
        </>
      ) : (
        <p>{t.outcomeNoServices}</p>
      )}
    </div>
  )
}
