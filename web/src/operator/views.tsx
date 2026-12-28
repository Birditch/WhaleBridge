'use client'
// Hub Administrator lists: searchable & filterable users, devices, and audit log.
import { useMemo, useState } from 'react'
import { OPERATOR_MESSAGES } from '@/i18n/operator'
import { useMessages, useSharedI18n } from '@/i18n/use-i18n'
import { now } from '@/lib/api'
import { byPresence, spent } from '@/lib/attention'
import { aboutOf } from '@/lib/audit'
import { currentLocale } from '@/lib/browser'
import { ago, day, num, size, stamp, time } from '@/lib/format'
import { limitName, limitValue, LIMITS } from '@/lib/billing'
import { presence } from '@/lib/meaning'
import { toAccount, toDevice } from '@/lib/routes'
import { Blank, CsvCopy, LoadMore, On, Pending, Points, Stale, Stat, Stats, Table, Title } from '@/hub/pieces'
import { ask, call, done, useMe, useSlot } from '@/hub/store'
import { SearchIcon } from '@/parts/icons'
import { adjust, giveDevicePack, givePack } from './adjust'
import { auditActionOf, Subject } from './audit'
import { ALL, AUDIT, toUser, USERS, type Audited, type Owned, type User, type Users } from './data'

export const Waiting = ({ title, path }: { title: string; path: string }) => (
  <>
    <h1>{title}</h1>
    <Pending path={path} />
  </>
)

/** A way to put a list in order, and what it is called. */
export interface Sorting<K extends string> {
  label: string
  value: K
  options: [id: K, label: string][]
  on: (id: K) => void
}

/** What a list can be narrowed by: something typed, one of a few kinds, and the order it comes in. */
export function FilterBar<K extends string = string>({
  query,
  onQuery,
  placeholder,
  filters,
  active,
  onFilter,
  sort,
}: {
  query: string
  onQuery: (v: string) => void
  placeholder: string
  filters: [id: string, label: string, count?: number][]
  active: string
  onFilter: (id: string) => void
  sort?: Sorting<K>
}) {
  const { locale } = useMessages(OPERATOR_MESSAGES)
  return (
    <div className="toolbar">
      <label className="search">
        <SearchIcon />
        <input type="search" name="q" value={query} onChange={(e) => onQuery(e.target.value)} placeholder={placeholder} aria-label={placeholder} />
      </label>
      <div className="tools">
        <div className="filter-pills" role="group">
          {filters.map(([id, label, count]) => (
            <button key={id} type="button" className="filter-pill" aria-pressed={active === id} onClick={() => onFilter(id)}>
              {label}
              {count !== undefined && <span className="count">{num(count, locale)}</span>}
            </button>
          ))}
        </div>
        {sort && (
          <select name="sort" aria-label={sort.label} value={sort.value} onChange={(e) => sort.on(e.target.value as K)}>
            {sort.options.map(([id, label]) => (
              <option key={id} value={id}>
                {label}
              </option>
            ))}
          </select>
        )}
      </div>
    </div>
  )
}

const setUser = (u: User, disabled: boolean) => async () => {
  await call('PATCH', toUser(u), { disabled })
  const m = OPERATOR_MESSAGES[currentLocale()]
  await done(disabled ? m.toastUserDisabled(u.login) : m.toastUserEnabled(u.login), USERS)
}

export function toggle(u: User) {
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

/** The plan of an account and until when, or that it ran out. */
export function PlanOf({ u, plans }: { u: User; plans: Users['plans'] }) {
  const { t } = useMessages(OPERATOR_MESSAGES)
  return (
    <>
      {u.plan ? u.plan.name : <span className="dim">{t.usersNoPlan}</span>}
      {u.plan && <small>{u.plan.until ? t.usersPlanUntil(day(u.plan.until)) : t.usersPlanForGood}</small>}
      {u.lapsed && <On tone="warn">{t.usersLapsed(u.lapsed, plans.find((p) => p.id === u.lapsed)?.name)}</On>}
    </>
  )
}

function PlanCell({ u, plans }: { u: User; plans: Users['plans'] }) {
  const { locale, t } = useMessages(OPERATOR_MESSAGES)
  const own = LIMITS.filter((k) => u.own?.[k] !== undefined)
  const [is, sep] = locale === 'en' ? [': ', ', '] : ['：', '，']
  return (
    <>
      <PlanOf u={u} plans={plans} />
      {(u.extraDevices ?? 0) > 0 && <span className="pill ok">{t.usersExtraDevices(num(u.extraDevices ?? 0, locale))}</span>}
      {own.length > 0 && (
        <>
          <span className="pill acc">{t.usersOwn}</span>
          <small>{own.map((k) => `${limitName(k, locale)}${is}${limitValue(k, u.own?.[k] ?? 0, locale)}`).join(sep)}</small>
        </>
      )}
    </>
  )
}

export function TrafficCell({ u }: { u: User }) {
  const { t } = useMessages(OPERATOR_MESSAGES)
  const quota = u.limits.quota
  return (
    <>
      {size(u.bytes)}
      {spent(u) ? (
        <On tone="err">{t.usersQuotaExhausted}</On>
      ) : (
        <small>{!quota ? t.usersQuotaNone : u.bytes >= quota ? t.usersOnPacks(size(quota)) : t.usersQuotaLimit(size(quota))}</small>
      )}
      {u.spare > 0 && <small>{t.usersSpare(size(u.spare))}</small>}
    </>
  )
}

/** What an administrator can do to an account. In a row of a list the buttons are small. */
export function Acts({ u, all, small }: { u: User; all: Users; small?: boolean }) {
  const { t } = useMessages(OPERATOR_MESSAGES)
  const me = useMe()
  const sm = small ? 'sm' : undefined
  return (
    <>
      <button type="button" className={sm} aria-label={t.usersAdjustAria(u.login)} onClick={() => adjust(u, all)}>
        {t.usersAdjustBtn}
      </button>
      <button type="button" className={sm} aria-label={t.usersDevicePacksAria(u.login)} onClick={() => giveDevicePack(u)}>
        {t.usersDevicePacksBtn}
      </button>
      <button type="button" className={sm} aria-label={t.usersPacksAria(u.login)} onClick={() => givePack(u)}>
        {t.usersPacksBtn}
      </button>
      {u.id === me.id ? (
        <span className="dim">{t.usersSelf}</span>
      ) : (
        <button
          type="button"
          className={[sm, !u.disabled && 'risky'].filter(Boolean).join(' ') || undefined}
          aria-label={u.disabled ? t.usersEnableAria(u.login) : t.usersDisableAria(u.login)}
          onClick={() => toggle(u)}
        >
          {u.disabled ? t.usersEnableBtn : t.usersDisableBtn}
        </button>
      )}
    </>
  )
}

const USER_ORDER = {
  seen: (a: User, b: User) => stamp(b.seen) - stamp(a.seen),
  traffic: (a: User, b: User) => b.bytes - a.bytes,
  devices: (a: User, b: User) => b.devices - a.devices || b.services - a.services,
  created: (a: User, b: User) => stamp(b.created) - stamp(a.created),
  name: () => 0,
}
type UserOrder = keyof typeof USER_ORDER
const USER_ORDERS = Object.keys(USER_ORDER) as UserOrder[]

export function UsersView() {
  const { locale, t } = useMessages(OPERATOR_MESSAGES)
  const j = useSlot<Users>(USERS).data
  const [query, setQuery] = useState('')
  const [filter, setFilter] = useState('all')
  const [order, setOrder] = useState<UserOrder>('seen')

  const filtered = useMemo(() => {
    if (!j) return []
    const q = query.trim().toLowerCase()
    return j.users
      .filter((u) => {
        if (filter === 'active' && u.disabled) return false
        if (filter === 'disabled' && !u.disabled) return false
        if (filter === 'quota' && !spent(u)) return false
        if (!q) return true
        return [u.login, u.name, u.note, String(u.id)].some((x) => x.toLowerCase().includes(q))
      })
      .sort((a, b) => USER_ORDER[order](a, b) || a.login.localeCompare(b.login))
  }, [j, query, filter, order])

  if (!j) return <Waiting title={t.tabs.users} path={USERS} />

  const off = j.users.filter((u) => u.disabled).length
  const filters: [string, string, number][] = [
    ['all', t.filterAll, j.users.length],
    ['active', t.filterActive, j.users.length - off],
    ['disabled', t.filterDisabled, off],
    ...(j.users.some((u) => u.limits.quota > 0) ? ([['quota', t.filterOverQuota, j.users.filter(spent).length]] as [string, string, number][]) : []),
  ]

  return (
    <>
      <Title
        sub={t.usersSub(num(filtered.length, locale), num(j.users.length, locale))}
        acts={
          <CsvCopy
            headers={['ID', t.usersColUser, t.usersColPlan, t.usersColResources, t.usersColTraffic(j.period), t.usersColActivity]}
            rows={filtered.map((u) => [
              u.id,
              u.login,
              u.plan ? u.plan.name : t.usersNoPlan,
              `${u.devices}/${u.limits.devices} (+${u.extraDevices ?? 0}), ${u.services} svc`,
              size(u.bytes),
              u.seen,
            ])}
          />
        }
      >
        {t.tabs.users}
      </Title>
      <Stale paths={[USERS]} />
      <FilterBar
        query={query}
        onQuery={setQuery}
        placeholder={t.searchUsersPlaceholder}
        filters={filters}
        active={filter}
        onFilter={setFilter}
        sort={{ label: t.sortAria, value: order, options: USER_ORDERS.map((k) => [k, t.sortUsers[k]]), on: setOrder }}
      />
      {filtered.length ? (
        <div className="card">
          <Table
            name="users"
            heads={[
              t.usersColUser,
              t.usersColPlan,
              t.usersColResources,
              t.usersColTraffic(j.period),
              t.usersColActivity,
              t.usersColActions,
            ]}
            rows={filtered.map((u) => ({
              key: u.id,
              cells: [
                <>
                  <a href={toAccount(u.id)}>{u.login}</a>
                  <small>
                    {u.name !== u.login && u.name + ' · '}ID {u.id}
                  </small>
                  {u.note && <small>{t.usersNote(u.note)}</small>}
                  {u.disabled && <On tone="pause">{t.usersDisabledTag}</On>}
                </>,
                <PlanCell key="plan" u={u} plans={j.plans} />,
                <>
                  {t.usersResources(num(u.devices, locale), num(u.services, locale))}
                  <small>{t.usersKeysCount(num(u.keys, locale))}</small>
                </>,
                <TrafficCell key="traffic" u={u} />,
                <>
                  {ago(u.seen, now(), locale)}
                  <small>{t.usersFirstLogin(day(u.created))}</small>
                </>,
                <div key="acts" className="acts tight">
                  <Acts u={u} all={j} small />
                </div>,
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

/** Devices, each leading to its page. owned leaves out whose they are, where that is known already. */
export function DeviceTable({ of, owned = false }: { of: Owned[]; owned?: boolean }) {
  const { locale, t } = useMessages(OPERATOR_MESSAGES)
  const { t: shared } = useSharedI18n()
  const heads = [t.devicesColDevice, t.devicesColUser, t.devicesColState, t.devicesColSystem, t.devicesColServices]
  return (
    <Table
      name="all"
      heads={owned ? heads.filter((h) => h !== t.devicesColUser) : heads}
      rows={of.map((d) => {
        const p = presence(d, now(), locale)
        const ready = d.services.filter((s) => s.state === 'ready').length
        const open = d.services.filter((s) => s.mode === 'public').length
        return {
          key: d.id,
          cells: [
            <>
              <a href={toDevice(d.id)}>{d.name}</a>
              <small className="mono">{d.id}</small>
            </>,
            ...(owned
              ? []
              : [
                  <a key="owner" href={toAccount(d.owner.id)}>
                    {d.owner.login}
                  </a>,
                ]),
            <>
              <On tone={p.tone}>{p.label}</On>
              <small>{p.more}</small>
            </>,
            <>
              {d.facts?.release || d.platform || shared.common.notReported}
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
  )
}

/** When a device was last there: since when it is connected, or when it was last seen. */
const latest = (d: Owned): number => Math.max(stamp(d.since), stamp(d.seen))

const DEVICE_ORDER = {
  online: byPresence,
  name: () => 0,
  owner: (a: Owned, b: Owned) => a.owner.login.localeCompare(b.owner.login),
  seen: (a: Owned, b: Owned) => latest(b) - latest(a),
}
type DeviceOrder = keyof typeof DEVICE_ORDER
const DEVICE_ORDERS = Object.keys(DEVICE_ORDER) as DeviceOrder[]

export function DevicesView() {
  const { locale, t } = useMessages(OPERATOR_MESSAGES)
  const devices = useSlot<{ devices: Owned[] }>(ALL).data?.devices
  const [query, setQuery] = useState('')
  const [filter, setFilter] = useState('all')
  const [order, setOrder] = useState<DeviceOrder>('online')

  const filtered = useMemo(() => {
    if (!devices) return []
    const q = query.trim().toLowerCase()
    return devices
      .filter((d) => {
        if (filter === 'online' && !d.online) return false
        if (filter === 'offline' && (d.online || d.vacant)) return false
        if (filter === 'vacant' && !d.vacant) return false
        if (!q) return true
        return (
          d.name.toLowerCase().includes(q) ||
          d.id.toLowerCase().includes(q) ||
          d.owner.login.toLowerCase().includes(q) ||
          (d.platform || '').toLowerCase().includes(q) ||
          (d.facts?.release || '').toLowerCase().includes(q)
        )
      })
      .sort((a, b) => DEVICE_ORDER[order](a, b) || a.name.localeCompare(b.name) || a.id.localeCompare(b.id))
  }, [devices, query, filter, order])

  if (!devices) return <Waiting title={t.tabs.devices} path={ALL} />
  const on = devices.filter((d) => d.online).length
  const offline = devices.filter((d) => !d.online && !d.vacant).length
  const vacant = devices.filter((d) => d.vacant).length
  const readyServices = devices.reduce((n, d) => n + d.services.filter((s) => s.state === 'ready').length, 0)

  return (
    <>
      <Title
        sub={t.devicesSub(num(filtered.length, locale), num(devices.length, locale))}
        acts={
          <CsvCopy
            headers={[t.devicesColDevice, t.deviceId, t.devicesColUser, t.devicesColState, t.devicesColSystem, t.devicesColServices]}
            rows={filtered.map((d) => [
              d.name,
              d.id,
              d.owner.login,
              d.online ? t.filterOnline : d.vacant ? t.filterVacant : t.filterOffline,
              d.facts?.release || d.platform || '',
              `${d.services.length} (${d.services.filter((s) => s.state === 'ready').length} ready)`,
            ])}
          />
        }
      >
        {t.tabs.devices}
      </Title>
      <Stale paths={[ALL]} />
      {devices.length ? (
        <>
          <Stats>
            <Stat k={t.devicesStatOnline} tone={on > 0 ? 'ok' : undefined}>
              {num(on, locale)}
            </Stat>
            <Stat k={t.devicesStatOffline} tone={offline > 0 ? 'warn' : undefined}>
              {num(offline, locale)}
            </Stat>
            <Stat k={t.devicesStatVacant}>{num(vacant, locale)}</Stat>
            <Stat k={t.devicesStatReady}>{num(readyServices, locale)}</Stat>
          </Stats>
          <FilterBar
            query={query}
            onQuery={setQuery}
            placeholder={t.searchDevicesPlaceholder}
            filters={[
              ['all', t.filterAll, devices.length],
              ['online', t.filterOnline, on],
              ['offline', t.filterOffline, offline],
              ['vacant', t.filterVacant, vacant],
            ]}
            active={filter}
            onFilter={setFilter}
            sort={{ label: t.sortAria, value: order, options: DEVICE_ORDERS.map((k) => [k, t.sortDevices[k]]), on: setOrder }}
          />
          {filtered.length ? (
            <div className="card">
              <DeviceTable of={filtered} />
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

function auditCategory(action: string): string {
  if (action === 'login' || action === 'logout' || action.startsWith('login.') || action.startsWith('cli.')) return 'auth'
  if (action.startsWith('device.')) return 'device'
  if (action.startsWith('service.')) return 'service'
  if (action.startsWith('key.')) return 'key'
  if (action.startsWith('user.') || action.startsWith('admin.')) return 'user'
  if (action.startsWith('order.')) return 'order'
  return 'other'
}

export function AuditView({ depth, deepen }: { depth: number; deepen: (depth: number) => void }) {
  const { locale, t } = useMessages(OPERATOR_MESSAGES)
  const path = AUDIT + depth
  const entries = useSlot<{ entries: Audited[] }>(path).data?.entries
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
      const about = aboutOf(e.action, e.subject)
      return [
        userMap.get(e.user) ?? `ID ${e.user}`,
        e.name,
        e.subject,
        about.what === 'account' ? (userMap.get(about.id) ?? '') : '',
        e.origin,
        e.action,
        auditActionOf(e.action, locale) ?? '',
      ].some((x) => x.toLowerCase().includes(q))
    })
  }, [entries, query, cat, userMap, locale])

  // Wait for both AUDIT and USERS on first paint so actor logins never flicker as raw "ID 1001".
  if (!entries || (!users && !usersSlot.error)) return <Waiting title={t.tabs.audit} path={entries ? USERS : path} />

  return (
    <>
      <Title
        sub={t.auditSub(num(filtered.length, locale), num(entries.length, locale))}
        acts={
          <CsvCopy
            headers={[t.auditColAction, t.auditColUser, t.auditColSubject, t.auditColOrigin, t.auditColTime]}
            rows={filtered.map((e) => [
              auditActionOf(e.action, locale) ?? e.action,
              userMap.get(e.user) ?? `ID ${e.user}`,
              e.name ? `${e.name} (${e.subject})` : e.subject,
              e.origin,
              e.at,
            ])}
          />
        }
      >
        {t.tabs.audit}
      </Title>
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
              ['order', t.filterCatOrder],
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
                    <a key="who" href={toAccount(e.user)}>
                      {userMap.get(e.user) || 'ID ' + e.user}
                    </a>,
                    <Subject key="on" e={e} who={(id) => userMap.get(id)} />,
                    <code key="from">{e.origin}</code>,
                    time(e.at),
                  ],
                }))}
              />
              <LoadMore path={AUDIT} depth={depth} count={entries.length} deepen={deepen}>
                {t.auditLoadMore}
              </LoadMore>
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
