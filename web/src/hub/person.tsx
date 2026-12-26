'use client'
// How somebody signed in on the web, and what GitHub says of them to everybody.
import { INSIGHT_MESSAGES } from '@/i18n/insight'
import { useMessages } from '@/i18n/use-i18n'
import { browserOf } from '@/lib/agent'
import { day, num, time } from '@/lib/format'
import { profile } from '@/lib/safe'
import type { Entrance, Origins } from '@/lib/types'
import { Fact } from './pieces'

export function Person({ of: { logins, github } }: { of: Partial<Origins> }) {
  const { locale, t } = useMessages(INSIGHT_MESSAGES)
  if (!logins && !github) return <div className="card pad dim">{t.noLogins}</div>
  const login = (k: string, e: Entrance) => (
    <Fact
      k={k}
      more={
        <>
          {t.from(e.origin)}
          <br />
          {browserOf(e.agent) || e.agent}
        </>
      }
    >
      {time(e.at)}
    </Fact>
  )
  const page = profile(github?.profile)
  return (
    <div className="card pad">
      <dl className="kv">
        {logins && (
          <>
            {login(t.firstLogin, logins.first)}
            {login(t.latestLogin, logins.latest)}
            <Fact k={t.loginCount}>{t.times(num(logins.count, locale), logins.count === 1)}</Fact>
          </>
        )}
        {github && (
          <>
            <Fact k={t.githubSince}>{github.created ? day(github.created) : t.noGithub}</Fact>
            <Fact k={t.githubEmail} more={github.email && t.githubEmailNote}>
              {github.email || t.noGithub}
            </Fact>
            {page && (
              <Fact k={t.githubPage}>
                <a href={page} target="_blank" rel="noopener noreferrer">
                  {page.replace('https://', '')}
                </a>
              </Fact>
            )}
          </>
        )}
      </dl>
    </div>
  )
}
