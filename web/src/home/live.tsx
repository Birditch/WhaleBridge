'use client'
// Client islands for the landing page: login state CTA, invite/web notices, copyable steps, source link.
import { useState } from 'react'
import { HOME_MESSAGES } from '@/i18n/home'
import { useMessages, useSharedI18n } from '@/i18n/use-i18n'
import { useOrigin, useSearch } from '@/lib/browser'
import { signin } from '@/lib/routes'
import { CopyCommand } from '@/parts/command'
import { ArrowRightIcon, GithubIcon } from '@/parts/icons'
import { STEPS_BY_LOCALE } from './content'
import { useSummary } from './summary'

type NoticeKey = 'denied' | 'failed' | 'unavailable'
const NOTICE_KEYS: readonly NoticeKey[] = ['denied', 'failed', 'unavailable']

function useNotice(): NoticeKey | '' {
  const { data } = useSummary()
  const search = useSearch()
  if (data?.signedIn) return ''
  if (data && !data.login) return 'unavailable'
  const why = new URLSearchParams(search ?? '').get('login') ?? ''
  return NOTICE_KEYS.includes(why as NoticeKey) ? (why as NoticeKey) : ''
}

export function Notice() {
  const { t } = useMessages(HOME_MESSAGES)
  const key = useNotice()
  if (!key) return null
  const said = t.loginNotice[key]
  return (
    <div className="note warn" id="login" role="alert">
      <b>{said[0]}</b>
      <span>{said[1]}</span>
    </div>
  )
}

export function Enter() {
  const { t } = useMessages(HOME_MESSAGES)
  const { data } = useSummary()
  const closed = useNotice() === 'unavailable'
  if (closed) return null
  if (data?.signedIn)
    return (
      <a className="btn primary" href="/app">
        <span>{t.enterConsole}</span>
        <ArrowRightIcon className="icon-sm" />
      </a>
    )
  return (
    <a className="btn primary" href={signin('/app')}>
      <GithubIcon />
      <span>{t.signInGithub}</span>
    </a>
  )
}

export function HeaderEnter() {
  const { t } = useMessages(HOME_MESSAGES)
  const { data } = useSummary()
  if (data && !data.login) return null
  if (data?.signedIn) {
    return (
      <a className="btn primary header-cta" href="/app">
        <span>{t.enterConsole}</span>
        <ArrowRightIcon className="icon-xs" />
      </a>
    )
  }
  return (
    <a className="btn primary header-cta" href={signin('/app')}>
      <GithubIcon className="icon-xs" />
      <span>{t.signInShort}</span>
    </a>
  )
}

export function Invite() {
  const { t } = useMessages(HOME_MESSAGES)
  const { data } = useSummary()
  return (
    data?.signup === 'invite' &&
    !data.signedIn && (
      <p id="invite" className="dim">
        {t.inviteOnly}
      </p>
    )
  )
}

export function NoWeb() {
  const { t } = useMessages(HOME_MESSAGES)
  const { data } = useSummary()
  return (
    data &&
    !data.web && (
      <p className="note" id="noweb">
        {t.modesNoWeb}
      </p>
    )
  )
}

export function Steps() {
  const { locale, t: shared } = useSharedI18n()
  const origin = useOrigin()
  const [said, say] = useState('')
  const steps = STEPS_BY_LOCALE[locale]
  return (
    <>
      <ol className="steps">
        {steps.map((s, idx) => (
          <li key={s.id} className="card step-card">
            <div className="step-num" aria-hidden="true">
              {idx + 1}
            </div>
            <h3>{s.title}</h3>
            <CopyCommand
              text={origin ? s.command(origin) : s.command('https://bridge.example.com')}
              label={s.copies}
              onCopied={(ok) => say(ok ? shared.common.copiedCmdStatus : shared.common.selectedCmdStatus)}
            />
            <p>{s.note}</p>
          </li>
        ))}
      </ol>
      <p className="sr" role="status">
        {said}
      </p>
    </>
  )
}

export function Source() {
  const { t } = useSharedI18n()
  const repo = useSummary().data?.repo ?? ''
  return (
    <a
      href={/^https:\/\//.test(repo) ? repo : 'https://github.com/Birditch/WhaleBridge'}
      target="_blank"
      rel="noopener noreferrer"
    >
      {t.common.sourceCode}
    </a>
  )
}
