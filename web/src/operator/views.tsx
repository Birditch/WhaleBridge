'use client'
// Hub Administrator views: operational relay overview (zero host OS/Go/RAM/CPU/FD internals),
// searchable & filterable Users, All Devices, and Audit Log.
import { useMemo, useState, type ReactNode } from 'react'
import { OPERATOR_MESSAGES } from '@/i18n/operator'
import { useMessages, useSharedI18n } from '@/i18n/use-i18n'
import { now } from '@/lib/api'
import { currentLocale } from '@/lib/browser'
import { ago, day, ms, num, size, time } from '@/lib/format'
import { presence } from '@/lib/meaning'
import type { Device } from '@/lib/types'
import { Act, Blank, Fact, On, Pending, Points, Stale, Table, Title } from '@/hub/pieces'
import { ask, call, done, hasData, load, toast, useMe, useSlot } from '@/hub/store'
import { auditActionOf } from './audit'

export const OVERVIEW = '/api/v1/admin/overview'
export const USERS = '/api/v1/admin/users'
export const ALL = '/api/v1/admin/devices'
export const AUDIT = '/api/v1/admin/audit?limit='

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

interface User {
  id: number
  login: string
  name: string
  disabled: boolean
  devices: number
  services: number
  keys: number
  bytes: number
  created: string
  seen: string
}
interface Users {
  users: User[]
  period: string
  quota: number
}

const Waiting = ({ title, path }: { title: string; path: string }) => (
  <>
    <h1>{title}</h1>
    <Pending path={path} />
  </>
)

const Part = ({ title, children }: { title: string; children: ReactNode }) => (
  <section className="sect">
    <h2>{title}</h2>
    <div className="card pad">
      <dl className="kv">{children}</dl>
    </div>
  </section>
)

function FilterBar({
  query,
  onQuery,
  placeholder,
  filters,
  active,
  onFilter,
}: {
  query: string
  onQuery: (v: string) => void
  placeholder: string
  filters: [id: string, label: string][]
  active: string
  onFilter: (id: string) => void
}) {
  return (
    <div className="toolbar">
      <input
        type="search"
        className="search-input"
        value={query}
        onChange={(e) => onQuery(e.target.value)}
        placeholder={placeholder}
        aria-label={placeholder}
      />
      <div className="filter-pills" role="group">
        {filters.map(([id, label]) => (
          <button
            key={id}
            type="button"
            className="filter-pill"
            aria-pressed={active === id}
            onClick={() => onFilter(id)}
          >
            {label}
          </button>
        ))}
      </div>
    </div>
  )
}

export function OverviewView() {
  const { locale, t } = useMessages(OPERATOR_MESSAGES)
  const { t: shared } = useSharedI18n()
  const v = useSlot<Overview>(OVERVIEW).data
  if (!v) return <Waiting title={t.tabs.overview} path={OVERVIEW} />

  const slotRatio = v.limit > 0 ? Math.min(100, Math.round((v.slots / v.limit) * 100)) : 0
  return (
    <>
      <Title sub={t.overviewSub(time(v.since))}>{t.tabs.overview}</Title>
      <Stale paths={[OVERVIEW]} />

      <dl className="kpi-grid">
        <div className="card kpi-card">
          <dt>{t.kpiOnlineDevices}</dt>
          <dd>{num(v.devices, locale)}</dd>
        </div>
        <div className="card kpi-card">
          <dt>{t.kpiReachableServices}</dt>
          <dd>
            {num(v.routesReady, locale)}
            <small>{t.kpiReachableSub(num(v.routesOnline, locale), num(v.routes, locale))}</small>
          </dd>
        </div>
        <div className="card kpi-card">
          <dt>{t.kpiActiveStreams}</dt>
          <dd>
            {num(v.streamsActive, locale)}
            <small>{t.kpiActiveStreamsSub(num(v.waiting, locale))}</small>
          </dd>
        </div>
        <div className="card kpi-card">
          <dt>{t.kpiSlotCapacity}</dt>
          <dd>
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
            <small>{`${slotRatio}%`}</small>
          </dd>
        </div>
      </dl>

      <Part title={t.partTraffic}>
        <Fact k={t.factTotalStreams}>{num(v.streamsTotal, locale)}</Fact>
        <Fact k={t.factToDevices}>{size(v.bytesUp)}</Fact>
        <Fact k={t.factFromDevices}>{size(v.bytesDown)}</Fact>
        <Fact k={t.factWaiting} tone={v.waiting > 0 ? 'warn' : undefined}>
          {num(v.waiting, locale)}
        </Fact>
        <Fact k={t.factQueueTimeouts} tone={v.queueTimeoutsTotal > 0 ? 'warn' : undefined}>
          {num(v.queueTimeoutsTotal, locale)}
        </Fact>
        <Fact k={t.factMeanSetup}>
          {v.setupsTotal ? ms((v.setupSecondsTotal / v.setupsTotal) * 1000, locale) : shared.common.noData}
        </Fact>
      </Part>

      <Part title={t.partStability}>
        <Fact k={t.factConnectedServices} more={t.factConnectedServicesMore}>
          {`${num(v.routesOnline, locale)} / ${num(v.routes, locale)}`}
        </Fact>
        <Fact k={t.factMeanRtt}>
          {v.rttSecondsMean ? ms(v.rttSecondsMean * 1000, locale) : shared.common.noData}
        </Fact>
        <Fact k={t.factAnomalies} more={t.factAnomaliesMore} tone={v.anomaliesTotal > 0 ? 'warn' : undefined}>
          {num(v.anomaliesTotal, locale)}
        </Fact>
        <Fact k={t.factReconnects}>{num(v.reconnectsTotal, locale)}</Fact>
        <Fact k={t.factFailovers}>{num(v.failoversTotal, locale)}</Fact>
        <Fact k={t.factTlsHandshakes} more={t.factTlsResumed(num(v.handshakesResumed, locale))}>
          {num(v.handshakesTotal, locale)}
        </Fact>
      </Part>
    </>
  )
}

const setUser = (u: User, disabled: boolean) => async () => {
  await call('PATCH', USERS + '/' + encodeURIComponent(u.id), { disabled })
  const m = OPERATOR_MESSAGES[currentLocale()]
  await done(disabled ? m.toastUserDisabled(u.login) : m.toastUserEnabled(u.login), USERS)
}

function toggle(u: User) {
  const m = OPERATOR_MESSAGES[currentLocale()]
  if (u.disabled) {
    ask({
      title: m.dlgEnableUserTitle(u.login),
      body: <Points of={m.dlgEnableUserPoints} />,
      yes: m.dlgEnableUserYes,
      tone: 'primary',
      submit: setUser(u, false),
    })
  } else {
    ask({
      title: m.dlgDisableUserTitle(u.login),
      body: <Points of={m.dlgDisableUserPoints(u.devices, u.services)} />,
      yes: m.dlgDisableUserYes,
      tone: 'danger',
      submit: setUser(u, true),
    })
  }
}

export function UsersView() {
  const { locale, t } = useMessages(OPERATOR_MESSAGES)
  const me = useMe()
  const j = useSlot<Users>(USERS).data
  const [query, setQuery] = useState('')
  const [filter, setFilter] = useState('all')

  const filtered = useMemo(() => {
    if (!j) return []
    const q = query.trim().toLowerCase()
    return j.users.filter((u) => {
      if (filter === 'active' && u.disabled) return false
      if (filter === 'disabled' && !u.disabled) return false
      if (filter === 'quota' && !(j.quota > 0 && u.bytes >= j.quota)) return false
      if (!q) return true
      return u.login.toLowerCase().includes(q) || u.name.toLowerCase().includes(q) || String(u.id).includes(q)
    })
  }, [j, query, filter])

  if (!j) return <Waiting title={t.tabs.users} path={USERS} />

  const filters: [string, string][] = [
    ['all', t.filterAll],
    ['active', t.filterActive],
    ['disabled', t.filterDisabled],
    ...(j.quota > 0 ? ([['quota', t.filterOverQuota]] as [string, string][]) : []),
  ]

  return (
    <>
      <Title sub={t.usersSub(num(filtered.length, locale), num(j.users.length, locale))}>{t.tabs.users}</Title>
      <Stale paths={[USERS]} />
      <FilterBar
        query={query}
        onQuery={setQuery}
        placeholder={t.searchUsersPlaceholder}
        filters={filters}
        active={filter}
        onFilter={setFilter}
      />
      {filtered.length ? (
        <div className="card">
          <Table
            name="users"
            heads={[t.usersColUser, t.usersColResources, t.usersColTraffic(j.period), t.usersColActivity, t.usersColActions]}
            rows={filtered.map((u) => ({
              key: u.id,
              cells: [
                <>
                  {u.login}
                  <small>
                    {u.name !== u.login && u.name + ' · '}ID {u.id}
                  </small>
                  {u.disabled && <On tone="pause">{t.usersDisabledTag}</On>}
                </>,
                <>
                  {t.usersResources(num(u.devices, locale), num(u.services, locale))}
                  <small>{t.usersKeysCount(num(u.keys, locale))}</small>
                </>,
                <>
                  {size(u.bytes)}
                  {j.quota > 0 && (
                    <small>
                      {u.bytes >= j.quota ? (
                        <On tone="err">{t.usersQuotaExhausted}</On>
                      ) : (
                        t.usersQuotaLimit(size(j.quota))
                      )}
                    </small>
                  )}
                </>,
                <>
                  {ago(u.seen, now(), locale)}
                  <small>{t.usersFirstLogin(day(u.created))}</small>
                </>,
                u.id === me.id ? (
                  <span className="dim">{t.usersSelf}</span>
                ) : (
                  <button
                    type="button"
                    className={u.disabled ? undefined : 'risky'}
                    aria-label={u.disabled ? t.usersEnableAria(u.login) : t.usersDisableAria(u.login)}
                    onClick={() => toggle(u)}
                  >
                    {u.disabled ? t.usersEnableBtn : t.usersDisableBtn}
                  </button>
                ),
              ],
            }))}
          />
        </div>
      ) : (
        <div className="card pad dim">{t.noMatchingRows}</div>
      )}
    </>
  )
}

export function DevicesView() {
  const { locale, t } = useMessages(OPERATOR_MESSAGES)
  const { t: shared } = useSharedI18n()
  const devices = useSlot<{ devices: (Device & { owner: { login: string } })[] }>(ALL).data?.devices
  const [query, setQuery] = useState('')
  const [filter, setFilter] = useState('all')

  const filtered = useMemo(() => {
    if (!devices) return []
    const q = query.trim().toLowerCase()
    return devices.filter((d) => {
      if (filter === 'online' && !d.online) return false
      if (filter === 'offline' && (d.online || d.vacant)) return false
      if (filter === 'vacant' && !d.vacant) return false
      if (!q) return true
      return (
        d.name.toLowerCase().includes(q) ||
        d.id.toLowerCase().includes(q) ||
        d.owner.login.toLowerCase().includes(q) ||
        (d.platform || '').toLowerCase().includes(q)
      )
    })
  }, [devices, query, filter])

  if (!devices) return <Waiting title={t.tabs.devices} path={ALL} />

  return (
    <>
      <Title sub={t.devicesSub(num(filtered.length, locale), num(devices.length, locale))}>{t.tabs.devices}</Title>
      <Stale paths={[ALL]} />
      {devices.length ? (
        <>
          <FilterBar
            query={query}
            onQuery={setQuery}
            placeholder={t.searchDevicesPlaceholder}
            filters={[
              ['all', t.filterAll],
              ['online', t.filterOnline],
              ['offline', t.filterOffline],
              ['vacant', t.filterVacant],
            ]}
            active={filter}
            onFilter={setFilter}
          />
          {filtered.length ? (
            <div className="card">
              <Table
                name="all"
                heads={[t.devicesColDevice, t.devicesColUser, t.devicesColState, t.devicesColSystem, t.devicesColServices]}
                rows={filtered.map((d) => {
                  const p = presence(d, now(), locale)
                  const ready = d.services.filter((s) => s.state === 'ready').length
                  const open = d.services.filter((s) => s.mode === 'public').length
                  return {
                    key: d.id,
                    cells: [
                      <>
                        {d.name}
                        <small className="mono">{d.id}</small>
                      </>,
                      d.owner.login,
                      <>
                        <On tone={p.tone}>{p.label}</On>
                        <small>{p.more}</small>
                      </>,
                      <>
                        {d.platform || shared.common.notReported}
                        {d.version && <small>whale {d.version}</small>}
                      </>,
                      d.services.length ? (
                        <>
                          {t.devicesServicesCount(d.services.length, ready)}
                          {open > 0 && <small>{t.devicesPublicCount(open)}</small>}
                        </>
                      ) : (
                        shared.common.none
                      ),
                    ],
                  }
                })}
              />
            </div>
          ) : (
            <div className="card pad dim">{t.noMatchingRows}</div>
          )}
        </>
      ) : (
        <Blank title={t.devicesEmptyTitle} text={t.devicesEmptyBody} />
      )}
    </>
  )
}

interface Entry {
  action: string
  user: number
  subject: string
  origin: string
  at: string
}
const MOST = 500

function auditCategory(action: string): string {
  if (action === 'login' || action === 'logout' || action.startsWith('login.') || action.startsWith('cli.')) return 'auth'
  if (action.startsWith('device.')) return 'device'
  if (action.startsWith('service.')) return 'service'
  if (action.startsWith('key.')) return 'key'
  if (action.startsWith('user.')) return 'user'
  return 'other'
}

export function AuditView({ depth, deepen }: { depth: number; deepen: (depth: number) => void }) {
  const { locale, t } = useMessages(OPERATOR_MESSAGES)
  const path = AUDIT + depth
  const entries = useSlot<{ entries: Entry[] }>(path).data?.entries
  const usersSlot = useSlot<Users>(USERS)
  const users = usersSlot.data?.users
  const [query, setQuery] = useState('')
  const [cat, setCat] = useState('all')

  const userMap = useMemo(() => {
    const map = new Map<number, string>()
    for (const u of users ?? []) map.set(u.id, u.login)
    return map
  }, [users])

  const filtered = useMemo(() => {
    if (!entries) return []
    const q = query.trim().toLowerCase()
    return entries.filter((e) => {
      if (cat !== 'all' && auditCategory(e.action) !== cat) return false
      if (!q) return true
      const actor = userMap.get(e.user) ?? `ID ${e.user}`
      const actionLabel = auditActionOf(e.action, locale) ?? e.action
      return (
        actor.toLowerCase().includes(q) ||
        e.subject.toLowerCase().includes(q) ||
        e.origin.toLowerCase().includes(q) ||
        e.action.toLowerCase().includes(q) ||
        actionLabel.toLowerCase().includes(q)
      )
    })
  }, [entries, query, cat, userMap, locale])

  // Wait for both AUDIT and USERS on first paint so actor logins never flicker as raw "ID 1001".
  if (!entries || (!users && !usersSlot.error)) return <Waiting title={t.tabs.audit} path={entries ? USERS : path} />
  const who = (id: number) => userMap.get(id) || 'ID ' + id

  return (
    <>
      <Title sub={t.auditSub(num(filtered.length, locale), num(entries.length, locale))}>{t.tabs.audit}</Title>
      <Stale paths={[path, USERS]} />
      {entries.length ? (
        <>
          <FilterBar
            query={query}
            onQuery={setQuery}
            placeholder={t.searchAuditPlaceholder}
            filters={[
              ['all', t.filterAll],
              ['auth', t.filterCatAuth],
              ['device', t.filterCatDevice],
              ['service', t.filterCatService],
              ['key', t.filterCatKey],
              ['user', t.filterCatUser],
            ]}
            active={cat}
            onFilter={setCat}
          />
          {filtered.length ? (
            <div className="card">
              <Table
                name="audit"
                heads={[t.auditColAction, t.auditColUser, t.auditColSubject, t.auditColOrigin, t.auditColTime]}
                num={4}
                rows={filtered.map((e, i) => ({
                  key: `${e.at}-${e.user}-${e.action}-${e.subject}-${i}`,
                  cells: [
                    auditActionOf(e.action, locale) ?? <code>{e.action}</code>,
                    who(e.user),
                    <code key="on">{e.action.startsWith('user.') ? who(Number(e.subject)) : e.subject}</code>,
                    <code key="from">{e.origin}</code>,
                    time(e.at),
                  ],
                }))}
              />
              {depth < MOST && entries.length === depth && (
                <div className="pad">
                  <Act
                    run={async () => {
                      await load(AUDIT + MOST)
                      if (hasData(AUDIT + MOST)) deepen(MOST)
                      else toast(OPERATOR_MESSAGES[currentLocale()].auditLoadMoreFailed)
                    }}
                  >
                    {t.auditLoadMore}
                  </Act>
                </div>
              )}
            </div>
          ) : (
            <div className="card pad dim">{t.noMatchingRows}</div>
          )}
        </>
      ) : (
        <Blank title={t.auditEmptyTitle} text={t.auditEmptyBody} />
      )}
    </>
  )
}
