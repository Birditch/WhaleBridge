'use client'
// The first page of /admin: what there is on the hub, what wants doing, who uses it most, what was done last, and how
// the relay is holding up. Nothing of the host it runs on.
import type { ReactNode } from 'react'
import { OPERATOR_MESSAGES } from '@/i18n/operator'
import { useMessages, useSharedI18n } from '@/i18n/use-i18n'
import { now } from '@/lib/api'
import { heaviest, todos, type Todo } from '@/lib/attention'
import { aboutOf } from '@/lib/audit'
import { ago, ms, num, size, time } from '@/lib/format'
import { toAccount, toTraffic } from '@/lib/routes'
import { Fact, FEW, On, Stale, Stat, Stats, Title } from '@/hub/pieces'
import { useSlot } from '@/hub/store'
import { Glance } from '@/hub/traffic'
import { AlertIcon } from '@/parts/icons'
import { auditActionOf, Subject } from './audit'
import { AUDIT, OVERVIEW, TRAFFIC, USERS, type Audited, type User, type Users } from './data'
import { Lookup } from './lookup'
import { Waiting } from './views'

interface Overview {
  since: string
  devices: number
  routes: number
  routesOnline: number
  routesReady: number
  rttSecondsMean: number
  streamsActive: number
  streamsTotal: number
  bytesUp: number
  bytesDown: number
  slots: number
  limit: number
  waiting: number
  queueTimeoutsTotal: number
  setupsTotal: number
  setupSecondsTotal: number
  anomaliesTotal: number
  reconnectsTotal: number
  failoversTotal: number
  handshakesTotal: number
  handshakesResumed: number
}

/** How much of each list fits on the first page; the rest is one link away. */
const SHOWN = 6
const TOP = 5
const LATEST = 6

const Part = ({ title, children }: { title: string; children: ReactNode }) => (
  <section className="sect">
    <h2>{title}</h2>
    <div className="card pad">
      <dl className="kv">{children}</dl>
    </div>
  </section>
)

/** What wants doing, each line leading to the account it is about. */
function Todos({ of }: { of: Todo[] }) {
  const { locale, t } = useMessages(OPERATOR_MESSAGES)
  const said = (x: Todo): string =>
    x.kind === 'quota' ? t.todoQuota : x.kind === 'lapsed' ? t.todoLapsed : x.kind === 'slots' ? t.todoSlots(x.n ?? 0) : t.todoWaiting(x.n ?? 0)
  return (
    <section className="card attn" aria-label={t.statTodo}>
      <h2>
        <AlertIcon />
        {t.statTodo}
      </h2>
      <ul>
        {of.slice(0, SHOWN).map((x) => (
          <li key={x.key}>
            {x.href ? <a href={x.href}>{x.who}</a> : <b>{t.todoRelay}</b>}
            <On tone={x.tone}>{said(x)}</On>
          </li>
        ))}
      </ul>
      {of.length > SHOWN && <p className="dim">{t.todoMore(num(of.length - SHOWN, locale))}</p>}
    </section>
  )
}

/** The accounts that moved the most this month, each bar against the heaviest of them. */
function Top({ users, period }: { users: User[]; period: string }) {
  const { t } = useMessages(OPERATOR_MESSAGES)
  const top = heaviest(users, TOP)
  const most = top[0]?.bytes ?? 0
  return (
    <section className="sect">
      <h2>{t.topTitle(period)}</h2>
      <div className="card ranks">
        {top.length ? (
          <ol>
            {top.map((u) => (
              <li key={u.id}>
                <a href={toAccount(u.id)}>{u.login}</a>
                <b>{size(u.bytes)}</b>
                <meter min={0} max={most} value={u.bytes} aria-hidden="true" />
                <small>{u.limits.quota ? t.usersQuotaLimit(size(u.limits.quota)) : t.usersQuotaNone}</small>
              </li>
            ))}
          </ol>
        ) : (
          <p className="dim">{t.topNone}</p>
        )}
        <p className="all">
          <a href="#/users">{t.topAll}</a>
        </p>
      </div>
    </section>
  )
}

/** What was done on the hub last, by whom and to what. */
function Latest({ users }: { users: User[] }) {
  const { locale, t } = useMessages(OPERATOR_MESSAGES)
  const { t: shared } = useSharedI18n()
  const { data, error } = useSlot<{ entries: Audited[] }>(AUDIT + FEW)
  const login = (id: number) => users.find((u) => u.id === id)?.login
  return (
    <section className="sect">
      <h2>{t.recentTitle}</h2>
      <div className="card ranks">
        {!data ? (
          <p role="status">{error ?? shared.common.loading}</p>
        ) : data.entries.length ? (
          <ul>
            {data.entries.slice(0, LATEST).map((e, i) => {
              // Somebody who signs in does it to nobody but themselves: the name is not said twice.
              const about = aboutOf(e.action, e.subject)
              const own = about.what === 'account' ? about.id === e.user : about.what === 'text' && (!about.text || about.text === login(e.user))
              return (
                <li key={`${e.at}-${e.user}-${e.action}-${e.subject}-${i}`}>
                  <span>{auditActionOf(e.action, locale) ?? <code>{e.action}</code>}</span>
                  <time dateTime={e.at} title={time(e.at)}>
                    {ago(e.at, now(), locale)}
                  </time>
                  <small>
                    {t.recentBy} <a href={toAccount(e.user)}>{login(e.user) || 'ID ' + e.user}</a>
                    {!own && (
                      <>
                        {' · '}
                        <Subject e={e} who={login} />
                      </>
                    )}
                  </small>
                </li>
              )
            })}
          </ul>
        ) : (
          <p className="dim">{t.recentNone}</p>
        )}
        <p className="all">
          <a href="#/audit">{t.recentAll}</a>
        </p>
      </div>
    </section>
  )
}

export function OverviewView() {
  const { locale, t } = useMessages(OPERATOR_MESSAGES)
  const { t: shared } = useSharedI18n()
  const v = useSlot<Overview>(OVERVIEW).data
  const all = useSlot<Users>(USERS).data
  if (!v || !all) return <Waiting title={t.tabs.overview} path={v ? USERS : OVERVIEW} />

  const users = all.users
  const sum = (of: (u: User) => number) => users.reduce((n, u) => n + of(u), 0)
  const wrong = todos(users, v)
  return (
    <>
      <Title>{t.tabs.overview}</Title>
      <Stale paths={[OVERVIEW, USERS]} />
      <Stats>
        <Stat
          k={t.statAccounts}
          href="#/users"
          more={t.statAccountsSub(num(users.filter((u) => u.bytes > 0).length, locale), users.filter((u) => u.disabled).length)}
        >
          {t.statAccountsValue(num(users.length, locale))}
        </Stat>
        <Stat
          k={t.statDevices}
          href="#/devices"
          more={t.statDevicesSub(num(sum((u) => u.devices), locale), num(v.routesReady, locale))}
        >
          {t.statDevicesValue(num(v.devices, locale))}
        </Stat>
        <Stat k={t.usersColTraffic(all.period)} href={toTraffic({ span: 'day' })} more={t.statTrafficMore}>
          {size(sum((u) => u.bytes))}
        </Stat>
        <Stat
          k={t.statTodo}
          href={wrong[0]?.href ?? (wrong.length ? '#/users' : undefined)}
          tone={wrong.some((x) => x.tone === 'err') ? 'err' : wrong.length ? 'warn' : 'ok'}
          more={wrong.length ? t.statTodoSub : t.statTodoNoneSub}
        >
          {wrong.length ? t.statTodoCount(num(wrong.length, locale)) : t.statTodoNone}
        </Stat>
      </Stats>
      {wrong.length > 0 && <Todos of={wrong} />}
      <Lookup />
      <Glance base={TRAFFIC} look={{ span: 'hour' }} />
      <div className="duo">
        <Top users={users} period={all.period} />
        <Latest users={users} />
      </div>

      <section className="sect">
        <h2>{t.partNow}</h2>
        <Stats>
          <Stat k={t.kpiActiveStreams} more={t.kpiActiveStreamsSub(num(v.waiting, locale))} tone={v.waiting > 0 ? 'warn' : undefined}>
            {num(v.streamsActive, locale)}
          </Stat>
          <Stat
            k={t.kpiSlotCapacity}
            more={v.limit > 0 ? t.kpiSlotSub(Math.round((v.slots / v.limit) * 100)) : undefined}
            tone={v.limit > 0 && v.slots / v.limit >= 0.9 ? 'err' : v.limit > 0 && v.slots / v.limit >= 0.75 ? 'warn' : undefined}
          >
            {`${num(v.slots, locale)} / ${num(v.limit, locale)}`}
            {v.limit > 0 && (
              <meter
                min={0}
                max={v.limit}
                low={v.limit * 0.75}
                high={v.limit * 0.9}
                optimum={0}
                value={Math.min(v.slots, v.limit)}
                aria-label={t.kpiSlotAria}
              />
            )}
          </Stat>
          <Stat k={t.factConnectedServices} more={t.factConnectedServicesMore}>
            {`${num(v.routesOnline, locale)} / ${num(v.routes, locale)}`}
          </Stat>
          <Stat k={t.factMeanRtt}>{v.rttSecondsMean ? ms(v.rttSecondsMean * 1000, locale) : shared.common.noData}</Stat>
        </Stats>
        <p className="lead dim">{t.runtimeLead(time(v.since))}</p>
      </section>

      <Part title={t.partTraffic}>
        <Fact k={t.factTotalStreams}>{num(v.streamsTotal, locale)}</Fact>
        <Fact k={t.factToDevices}>{size(v.bytesUp)}</Fact>
        <Fact k={t.factFromDevices}>{size(v.bytesDown)}</Fact>
        <Fact k={t.factQueueTimeouts} tone={v.queueTimeoutsTotal > 0 ? 'warn' : undefined}>
          {num(v.queueTimeoutsTotal, locale)}
        </Fact>
        <Fact k={t.factMeanSetup}>
          {v.setupsTotal ? ms((v.setupSecondsTotal / v.setupsTotal) * 1000, locale) : shared.common.noData}
        </Fact>
      </Part>

      <Part title={t.partStability}>
        <Fact k={t.factAnomalies} more={t.factAnomaliesMore} tone={v.anomaliesTotal > 0 ? 'warn' : undefined}>
          {num(v.anomaliesTotal, locale)}
        </Fact>
        <Fact k={t.factReconnects}>{num(v.reconnectsTotal, locale)}</Fact>
        <Fact k={t.factFailovers}>{num(v.failoversTotal, locale)}</Fact>
        <Fact
          k={t.factTlsHandshakes}
          more={
            v.handshakesTotal > 0
              ? t.factTlsResumedRate(num(v.handshakesResumed, locale), Math.round((v.handshakesResumed / v.handshakesTotal) * 100))
              : t.factTlsResumed(num(v.handshakesResumed, locale))
          }
        >
          {num(v.handshakesTotal, locale)}
        </Fact>
      </Part>
    </>
  )
}
