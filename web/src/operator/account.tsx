'use client'
// One account, for whoever has to find out what happened to it.
import { useState, type ReactNode } from 'react'
import { INSIGHT_MESSAGES } from '@/i18n/insight'
import { OPERATOR_MESSAGES } from '@/i18n/operator'
import { useMessages } from '@/i18n/use-i18n'
import { now } from '@/lib/api'
import { aboutOf } from '@/lib/audit'
import { limitName, limitValue, LIMITS } from '@/lib/billing'
import { ago, day, num, size, time } from '@/lib/format'
import { toAccount, toDevice, USER_TABS, type UserTab } from '@/lib/routes'
import type { Happening } from '@/lib/types'
import { Happened, useTold } from '@/hub/machine'
import { Person } from '@/hub/person'
import { Back, Blank, Fact, On, Pending, Stale, Stat, Stats, Table, Tabs, Title } from '@/hub/pieces'
import { useSlot } from '@/hub/store'
import { Glance } from '@/hub/traffic'
import { auditActionOf, Subject } from './audit'
import { giveDevicePack, givePack } from './adjust'
import { devicesOf, exportOf, timelineOf, TRAFFIC, USERS, type Owned, type User, type Users } from './data'
import { Acts, DeviceTable, PlanOf, TrafficCell } from './views'

/** What people did and what became of the machines, in one list. */
interface Entry extends Happening {
  source: 'audit' | 'event'
  /** What the subject of an operation was called then. */
  name: string
  by: { id: number; login: string } | null
}

function Timeline({ u, users, devices, depth, deepen }: {
  u: User
  users: User[]
  devices: Owned[]
  depth: number
  deepen: (depth: number) => void
}) {
  const { locale, t } = useMessages(OPERATOR_MESSAGES)
  const { t: insight } = useMessages(INSIGHT_MESSAGES)
  const tell = useTold()
  const [source, setSource] = useState('all')
  const path = timelineOf(String(u.id))
  const entries = useSlot<{ entries: Entry[] }>(path + depth).data?.entries

  const cells = (e: Entry): ReactNode[] => {
    const origin = e.origin ? <code key="from">{e.origin}</code> : '–'
    if (e.source === 'event')
      return [
        ...tell(e, true),
        e.device ? (
          <a key="who" href={toDevice(e.device.id)}>
            {e.device.name || e.device.id}
          </a>
        ) : (
          '–'
        ),
        origin,
        time(e.at),
      ]
    // Nobody has to be told that the page of an account is about that account.
    const about = aboutOf(e.kind, e.detail)
    const own = about.what === 'account' ? about.id === u.id : e.by?.id === u.id && e.detail === u.login
    return [
      auditActionOf(e.kind, locale) ?? <code>{e.kind}</code>,
      own
        ? about.what === 'account' && about.bytes
          ? size(about.bytes)
          : about.what === 'account' && about.devices
            ? t.auditExtraDevices(num(about.devices, locale))
            : '–'
        : <Subject key="on" e={{ action: e.kind, subject: e.detail, name: e.name }} who={(id) => users.find((x) => x.id === id)?.login} devices={devices} />,
      !e.by ? '–' : e.by.id === u.id ? t.timelineSelf : <a key="who" href={toAccount(e.by.id)}>{e.by.login || 'ID ' + e.by.id}</a>,
      origin,
      time(e.at),
    ]
  }

  return (
    <section className="sect">
      <h2>{insight.events}</h2>
      <p className="lead dim">{t.timelineLead}</p>
      <div className="filter-pills" role="group" aria-label={insight.events}>
        {(
          [
            ['all', t.filterAll],
            ['audit', t.timelineDone],
            ['event', t.timelineHappened],
          ] as const
        ).map(([id, label]) => (
          <button key={id} type="button" className="filter-pill" aria-pressed={source === id} onClick={() => setSource(id)}>
            {label}
          </button>
        ))}
      </div>
      <Happened
        path={path}
        depth={depth}
        deepen={deepen}
        lines={(shown) => {
          if (!entries) return null
          const list = entries.filter((e) => source === 'all' || e.source === source)
          return {
            all: list.length,
            read: entries.length,
            table: (
              <Table
                name="events around"
                heads={[insight.colWhat, insight.colDetail, t.timelineWho, insight.colOrigin, insight.colTime]}
                rows={list.slice(0, shown).map((e, i) => ({ key: `${e.at}-${e.kind}-${e.detail}-${i}`, cells: cells(e) }))}
              />
            ),
          }
        }}
      />
    </section>
  )
}

export function AccountView({ id, tab, depth, deepen }: { id: string; tab: UserTab; depth: number; deepen: (depth: number) => void }) {
  const { locale, t } = useMessages(OPERATOR_MESSAGES)
  const { t: insight } = useMessages(INSIGHT_MESSAGES)
  const all = useSlot<Users>(USERS).data
  const devices = useSlot<{ devices: Owned[] }>(devicesOf(id)).data?.devices
  const u = all?.users.find((x) => String(x.id) === id)
  const back = <Back href="#/users">{t.tabs.users}</Back>
  if (!all || !u)
    return (
      <div>
        {back}
        {all ? <Blank title={t.accountMissing} text={t.accountMissingBody(id)} /> : <Pending path={USERS} />}
      </div>
    )
  return (
    <div>
      {back}
      <Title
        sub={
          <>
            {u.name && u.name !== u.login && u.name + ' · '}ID {u.id} {u.disabled && <On tone="pause">{t.usersDisabledTag}</On>}
          </>
        }
        acts={<Acts u={u} all={all} />}
      >
        {u.login}
      </Title>
      <Tabs
        label={t.userTabsAria}
        items={USER_TABS.map((k) => ({
          href: toAccount(id, k),
          text: t.userTabs[k],
          current: k === tab,
          count: k === 'devices' ? u.devices : undefined,
        }))}
      />
      <Stale paths={[USERS, devicesOf(id)]} />
      {tab === 'overview' && (
        <>
          <Stats>
            <Stat k={t.accountPlan}>
              <PlanOf u={u} plans={all.plans} />
            </Stat>
            <Stat k={t.usersColTraffic(all.period)}>
              <TrafficCell u={u} />
            </Stat>
            <Stat
              k={t.usersColResources}
              more={
                <>
                  {t.usersKeysCount(num(u.keys, locale))}
                  {(u.extraDevices ?? 0) > 0 && ` · ${t.usersExtraDevices(num(u.extraDevices ?? 0, locale))}`}
                </>
              }
            >
              {t.usersResources(num(u.devices, locale), num(u.services, locale))}
            </Stat>
            <Stat k={t.usersColActivity} more={t.usersFirstLogin(day(u.created))}>
              {ago(u.seen, now(), locale)}
            </Stat>
          </Stats>
          {u.note && <p className="lead dim">{t.usersNote(u.note)}</p>}
          <Glance base={TRAFFIC} look={{ span: 'hour', user: id }} />
        </>
      )}
      {tab === 'devices' && (
        <section className="sect">
          <h2>{t.accountDevices}</h2>
          {!devices ? (
            <Pending path={devicesOf(id)} />
          ) : (
            <div className={devices.length ? 'card' : 'card pad dim'}>
              {devices.length ? <DeviceTable of={devices} owned /> : t.accountNoDevices}
            </div>
          )}
        </section>
      )}
      {tab === 'events' && <Timeline u={u} users={all.users} devices={devices ?? []} depth={depth} deepen={deepen} />}
      {tab === 'more' && (
        <>
          <section className="sect">
            <h2>{t.accountLimits}</h2>
            <div className="card pad">
              <dl className="kv">
                {LIMITS.map((k) => (
                  <Fact
                    key={k}
                    k={limitName(k, locale)}
                    more={
                      k === 'devices' && (u.extraDevices ?? 0) > 0
                        ? [u.own?.[k] !== undefined && t.accountOwn, t.usersExtraDevices(num(u.extraDevices ?? 0, locale))]
                            .filter(Boolean)
                            .join(' · ')
                        : u.own?.[k] !== undefined && t.accountOwn
                    }
                  >
                    {limitValue(k, u.limits[k], locale)}
                  </Fact>
                ))}
              </dl>
            </div>
          </section>
          <section className="sect">
            <h2>{t.accountDevicePacks}</h2>
            <div className="card rows">
              {(u.devicePacks ?? []).length ? (
                (u.devicePacks ?? []).map((p) => (
                  <div key={p.id} className="line">
                    <div>
                      <b>{t.devicePackCount(num(p.count, locale))}</b>
                      <small>
                        {t.packUntil(day(p.expires))} · {p.source === 'admin' ? t.packFromAdmin : t.packFromOrder(p.source)}
                      </small>
                    </div>
                  </div>
                ))
              ) : (
                <p className="dim">{t.devicePacksNone}</p>
              )}
              <div className="line">
                <button type="button" className="sm" onClick={() => giveDevicePack(u)}>
                  {t.usersDevicePacksBtn}
                </button>
              </div>
            </div>
          </section>
          <section className="sect">
            <h2>{t.accountTrafficPacks}</h2>
            <div className="card rows">
              {u.packs.length ? (
                u.packs.map((p) => {
                  const left = Math.max(0, p.bytes - p.used)
                  return (
                    <div key={p.id} className="line">
                      <div>
                        <b>{left ? t.packLeft(size(left), size(p.bytes)) : t.packUsedUp(size(p.bytes))}</b>
                        <small>
                          {t.packUntil(day(p.expires))} · {p.source === 'admin' ? t.packFromAdmin : t.packFromOrder(p.source)}
                        </small>
                      </div>
                    </div>
                  )
                })
              ) : (
                <p className="dim">{t.packsNone}</p>
              )}
              <div className="line">
                <button type="button" className="sm" onClick={() => givePack(u)}>
                  {t.usersPacksBtn}
                </button>
              </div>
            </div>
          </section>
          <section className="sect">
            <h2>{insight.person}</h2>
            <Person of={u} />
          </section>
          <section className="sect">
            <h2>{t.export}</h2>
            <div className="card rows">
              <div className="line">
                <div>
                  <p>{t.exportHas}</p>
                  <p>{t.exportHasNot}</p>
                </div>
                <a className="btn" href={exportOf(id)} download>
                  {t.exportBtn}
                </a>
              </div>
            </div>
          </section>
        </>
      )}
    </div>
  )
}
