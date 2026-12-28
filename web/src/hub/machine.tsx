'use client'
// What the hub knows of a computer, and filterable history of what happened to it.
import { useMemo, useState, type ReactNode } from 'react'
import { INSIGHT_MESSAGES } from '@/i18n/insight'
import { useMessages, useSharedI18n } from '@/i18n/use-i18n'
import { now } from '@/lib/api'
import { eventOf } from '@/lib/events'
import { factLines } from '@/lib/facts'
import { ago, num, time } from '@/lib/format'
import type { Happening, Known, Sighting } from '@/lib/types'
import { SearchIcon } from '@/parts/icons'
import { Fact, LoadMore, On, Pending, Table } from './pieces'
import { useSlot } from './store'

export function Seen({ of }: { of: Pick<Known, 'enrolled' | 'called' | 'linked'> }) {
  const { locale, t } = useMessages(INSIGHT_MESSAGES)
  const { t: shared } = useSharedI18n()
  const one = (k: string, s: Sighting | null, said: (at: string) => string) => (
    <Fact k={k} more={s?.origin && t.from(s.origin)}>
      {s ? said(s.at) : shared.common.noData}
    </Fact>
  )
  return (
    <>
      {one(t.enrolled, of.enrolled, time)}
      {one(t.called, of.called, (at) => ago(at, now(), locale))}
      {one(t.linked, of.linked, time)}
    </>
  )
}

export function Machine({ of: { facts, first } }: { of: Pick<Known, 'facts' | 'first'> }) {
  const { locale, t } = useMessages(INSIGHT_MESSAGES)
  return (
    <section className="sect">
      <h2>{t.machine}</h2>
      <p className="lead dim">{facts ? `${t.machineLead}${locale === 'en' ? ' ' : ''}${t.machineSaid(time(facts.at))}` : t.machineNone}</p>
      {facts && (
        <div className="card pad">
          <dl className="kv">
            {factLines(facts, first, locale).map((l) => (
              <Fact key={l.key} k={l.label} more={l.was && t.firstWas(l.was)}>
                {l.value}
              </Fact>
            ))}
          </dl>
        </div>
      )}
    </section>
  )
}

const GLANCE = 15

export function Happened({ path, depth, deepen, lines }: {
  path: string
  depth: number
  deepen: (depth: number) => void
  lines: (shown: number) => { all: number; read?: number; table: ReactNode } | null
}) {
  const { locale, t } = useMessages(INSIGHT_MESSAGES)
  const [open, setOpen] = useState(false)
  const list = lines(open ? Infinity : GLANCE)
  if (!list) return <Pending path={path + depth} />
  return (
    <div className="card">
      {list.all ? list.table : <p className="pad dim">{t.eventsNone}</p>}
      {!open && list.all > GLANCE ? (
        <div className="pad">
          <button type="button" onClick={() => setOpen(true)}>
            {t.showRest(num(list.all, locale))}
          </button>
        </div>
      ) : (
        <LoadMore path={path} depth={depth} count={list.read ?? list.all} deepen={deepen}>
          {t.loadMost}
        </LoadMore>
      )}
    </div>
  )
}

export function useTold() {
  const { locale, t } = useMessages(INSIGHT_MESSAGES)
  return (e: Pick<Happening, 'kind' | 'code' | 'args' | 'detail'>, exact: boolean): [what: ReactNode, detail: ReactNode] => {
    const told = eventOf(e, locale)
    return [
      <On key="what" tone={told.tone}>
        {told.label}
      </On>,
      <>
        {told.text || '–'}
        {exact && told.raw && <small>{t.asRecorded(told.raw)}</small>}
      </>,
    ]
  }
}

type EventFilter = 'all' | 'conn' | 'change' | 'alert'

function eventGroup(kind: string): Exclude<EventFilter, 'all'> {
  if (kind === 'online' || kind === 'offline') return 'conn'
  if (kind === 'revoked' || kind === 'removed' || kind === 'dropped' || kind === 'quota_used' || kind === 'quota_restored') return 'alert'
  return 'change'
}

export function Events({ path, depth, deepen, exact = false }: {
  path: string
  depth: number
  deepen: (depth: number) => void
  exact?: boolean
}) {
  const { locale, t } = useMessages(INSIGHT_MESSAGES)
  const tell = useTold()
  const events = useSlot<{ events: (Happening & { id: string })[] }>(path + depth).data?.events
  const [cat, setCat] = useState<EventFilter>('all')
  const [query, setQuery] = useState('')

  const filtered = useMemo(() => {
    if (!events) return null
    const q = query.trim().toLowerCase()
    return events.filter((e) => {
      if (cat !== 'all' && eventGroup(e.kind) !== cat) return false
      if (!q) return true
      const told = eventOf(e, locale)
      return [told.label, told.text, e.detail, e.origin ?? '', e.code].some((s) => s.toLowerCase().includes(q))
    })
  }, [events, cat, query, locale])

  const counts = useMemo(() => {
    const c = { all: 0, conn: 0, change: 0, alert: 0 }
    for (const e of events ?? []) {
      c.all++
      c[eventGroup(e.kind)]++
    }
    return c
  }, [events])

  const filterLabels: [EventFilter, string][] =
    locale === 'en'
      ? [
          ['all', 'All'],
          ['conn', 'Online / Offline'],
          ['change', 'Cert & Changes'],
          ['alert', 'Alerts'],
        ]
      : [
          ['all', '全部'],
          ['conn', '上下线'],
          ['change', '证书与变更'],
          ['alert', '异常与限制'],
        ]

  return (
    <section className="sect">
      <h2>{t.events}</h2>
      <p className="lead dim">{t.eventsLead}</p>
      {events && events.length > 0 && (
        <div className="toolbar">
          <label className="search">
            <SearchIcon />
            <input
              type="search"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder={locale === 'en' ? 'Filter events by detail or IP…' : '按说明、来源 IP 或类型筛选…'}
              aria-label={locale === 'en' ? 'Filter events' : '筛选事件'}
            />
          </label>
          <div className="filter-pills" role="group" aria-label={t.events}>
            {filterLabels.map(([id, label]) => (
              <button key={id} type="button" className="filter-pill" aria-pressed={cat === id} onClick={() => setCat(id)}>
                {label}
                <span className="count">{num(counts[id], locale)}</span>
              </button>
            ))}
          </div>
        </div>
      )}
      <Happened
        path={path}
        depth={depth}
        deepen={deepen}
        lines={(shown) =>
          filtered
            ? {
                all: filtered.length,
                read: events?.length,
                table: (
                  <Table
                    name="events"
                    heads={[t.colWhat, t.colDetail, t.colOrigin, t.colTime]}
                    rows={filtered.slice(0, shown).map((e) => ({
                      key: e.id,
                      cells: [...tell(e, exact), e.origin ? <code key="from">{e.origin}</code> : '–', time(e.at)],
                    }))}
                  />
                ),
              }
            : null
        }
      />
    </section>
  )
}
