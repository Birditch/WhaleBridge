'use client'
// Traffic: how much moved and when, by account, device and service, with CSV export & share percentages.
import { Fragment, useState, type ReactNode } from 'react'
import { INSIGHT_MESSAGES } from '@/i18n/insight'
import { useMessages, useSharedI18n } from '@/i18n/use-i18n'
import { now } from '@/lib/api'
import { num, size, time } from '@/lib/format'
import { toAccount, toDevice, toService, toTraffic, type Look } from '@/lib/routes'
import { busiest, dayAfter, directly, partly, relayed, stretchName, trafficPath, unkept, utcDay } from '@/lib/traffic'
import type { Moved, Traffic } from '@/lib/types'
import { Chart } from './chart'
import { CsvCopy, Pending, Stale, Table, Title, type Row } from './pieces'
import { useSlot } from './store'

export type Names = Partial<Record<'user' | 'device' | 'service', (id: string) => string | undefined>>

function usePicked({ series }: Traffic): (of: (m: Moved) => number) => { picked: number; pick: (i: number) => void } {
  const [chosen, choose] = useState('')
  const at = series.findIndex((p) => p.at === chosen)
  return (of) => {
    const most = busiest(series, of)
    return { picked: at >= 0 ? at : most >= 0 ? most : series.length - 1, pick: (i) => choose(series[i]!.at) }
  }
}

function Remarks({ data }: { data: Traffic }) {
  const { t } = useMessages(INSIGHT_MESSAGES)
  const missing = unkept(data)
  const first = data.series[0]
  return (
    <>
      {!relayed(data.totals) && missing < data.series.length && <p className="dim">{t.nothing}</p>}
      {first && (missing > 0 || partly(first.at, data)) && <p className="dim">{t.notKeptNote(time(data.since))}</p>}
    </>
  )
}

function Charts({ data, look }: { data: Traffic; look: Look }) {
  const { t } = useMessages(INSIGHT_MESSAGES)
  const at = usePicked(data)
  const main = at(relayed)
  return (
    <>
      <div className="card pad">
        <h2>{t.relayedChart}</h2>
        <Chart data={data} way="relay" {...main}>
          {data.span === 'day' && (
            <a className="btn sm" href={toTraffic({ ...look, day: utcDay(data.series[main.picked]!.at) })}>
              {t.byHour}
            </a>
          )}
        </Chart>
        <Remarks data={data} />
      </div>
      {directly(data.totals) > 0 && (
        <div className="card pad">
          <h2>{t.directChart}</h2>
          <p className="dim">{t.directChartNote}</p>
          <Chart data={data} way="direct" {...at(directly)} />
        </div>
      )}
    </>
  )
}

function Figures({ m }: { m: Moved }) {
  const { locale, t } = useMessages(INSIGHT_MESSAGES)
  const rel = relayed(m)
  const dir = directly(m)
  const total = rel + dir
  const dirPct = total > 0 && dir > 0 ? Math.round((dir / total) * 100) : 0
  return (
    <dl className="card use">
      <div>
        <dt>{t.relayed}</dt>
        <dd>
          {size(rel)}
          <small>{`↑ ${t.toDevice} ${size(m.up)} · ↓ ${t.fromDevice} ${size(m.down)}`}</small>
        </dd>
      </div>
      <div>
        <dt>{t.streams}</dt>
        <dd>{num(m.streams, locale)}</dd>
      </div>
      <div>
        <dt>{t.direct}</dt>
        <dd>
          {size(dir)}
          {dirPct > 0 && <span className="pill ok direct-pct">{dirPct}%</span>}
          <small>{t.directNote}</small>
        </dd>
      </div>
    </dl>
  )
}

function Numbers({ data }: { data: Traffic }) {
  const { locale, t } = useMessages(INSIGHT_MESSAGES)
  const rows = data.series.filter((p) => relayed(p) || directly(p) || p.streams).reverse()
  if (!rows.length) return null
  const heads = [data.span === 'day' ? t.colDay : t.colWhen, t.toDevice, t.fromDevice, t.streams, t.direct]
  return (
    <details className="card numbers">
      <summary>
        <span>{t.numbers(data.span)}</span>
      </summary>
      <div className="numbers-tools">
        <CsvCopy
          headers={heads}
          rows={rows.map((p) => [stretchName(p.at, data.span), p.up, p.down, p.streams, directly(p)])}
        />
      </div>
      <Table
        name="moved"
        heads={heads}
        rows={rows.map((p) => ({
          key: p.at,
          cells: [stretchName(p.at, data.span), size(p.up), size(p.down), num(p.streams, locale), directly(p) ? size(directly(p)) : '–'],
        }))}
      />
    </details>
  )
}

function Shares<T extends Moved>({ title, head, list, whole, row, children }: {
  title: string
  head: string
  list: T[]
  whole: number
  row: (x: T) => { key: string | number; name: ReactNode }
  children?: ReactNode
}) {
  const { locale, t } = useMessages(INSIGHT_MESSAGES)
  if (!list.length) return null
  return (
    <section className="sect">
      <h2>{title}</h2>
      <div className="card">
        <Table
          name="shares"
          heads={[head, t.relayed, t.streams, t.direct]}
          rows={list.map((x): Row => {
            const { key, name } = row(x)
            const total = relayed(x)
            const pct = whole > 0 ? (total / whole) * 100 : 0
            return {
              key,
              cells: [
                name,
                <>
                  <span className="share-head">
                    <b>{size(total)}</b>
                    {whole > 0 && <span className="dim">{pct >= 1 ? `${pct.toFixed(1)}%` : '< 1%'}</span>}
                  </span>
                  <svg className="share" viewBox="0 0 100 6" preserveAspectRatio="none" aria-hidden="true">
                    <rect width="100" height="6" rx="3" />
                    <rect className="part" width={pct} height="6" rx="3" />
                  </svg>
                  <small>{`↑ ${size(x.up)} · ↓ ${size(x.down)}`}</small>
                </>,
                num(x.streams, locale),
                directly(x) ? size(directly(x)) : '–',
              ],
            }
          })}
        />
        {children}
      </div>
    </section>
  )
}

export function TrafficView({ base, look, names, admin = false }: { base: string; look: Look; names: Names; admin?: boolean }) {
  const { t } = useMessages(INSIGHT_MESSAGES)
  const path = trafficPath(base, look)
  const { data } = useSlot<Traffic>(path)
  const today = utcDay(now())
  const { day } = look
  const ranged = { ...look, day: undefined }
  const ranges = [
    [t.lastDay, { ...ranged, span: 'hour' }, !day && look.span === 'hour'],
    [t.lastMonth, { ...ranged, span: 'day' }, look.span === 'day'],
  ] as const

  const known: Record<'user' | 'device' | 'service', string | undefined> = {
    user: undefined,
    device: data?.devices.find((d) => d.id === look.device)?.name,
    service: data?.services.find((s) => s.id === look.service)?.name,
  }
  const only = (
    [
      ['user', t.onlyAccount, look.user && toAccount(look.user)],
      ['device', t.onlyDevice, look.device && toDevice(look.device)],
      ['service', t.onlyService, null],
    ] as const
  ).filter(([k]) => look[k])

  return (
    <div>
      <Title sub={day ? t.subOneDay(day) : look.span === 'day' ? t.subMonth : t.subDay}>{t.traffic}</Title>
      <div className="toolbar">
        <nav className="filter-pills" aria-label={t.rangeAria}>
          {ranges.map(([text, to, current]) => (
            <a key={text} className="filter-pill" href={toTraffic(to)} aria-current={current ? 'page' : undefined}>
              {text}
            </a>
          ))}
          {day && (
            <>
              <a className="filter-pill" href={toTraffic({ ...look, day: dayAfter(day, -1) })}>
                ← {t.dayBefore}
              </a>
              <span className="filter-pill" aria-current="page">
                {day}
              </span>
              {day < today && (
                <a className="filter-pill" href={toTraffic({ ...look, day: dayAfter(day) })}>
                  {t.dayAfter} →
                </a>
              )}
            </>
          )}
        </nav>
        {only.length > 0 && (
          <ul className="only">
            {only.map(([k, what, page]) => {
              const id = look[k]!
              const name = known[k] ?? names[k]?.(id) ?? id
              const rest = { ...look }
              delete rest[k]
              return (
                <li key={k}>
                  <span>{t.only(what)}</span>{' '}
                  {page ? <a href={page}>{name}</a> : <b>{name}</b>}
                  <a className="drop" href={toTraffic(rest)} aria-label={t.showAll(what)} title={t.showAll(what)}>
                    ×
                  </a>
                </li>
              )
            })}
          </ul>
        )}
      </div>
      <Stale paths={[path]} />
      {data ? <Answer data={data} look={look} admin={admin} /> : <Pending path={path} />}
    </div>
  )
}

const FIRST = 20

function Answer({ data, look, admin }: { data: Traffic; look: Look; admin: boolean }) {
  const { t } = useMessages(INSIGHT_MESSAGES)
  const whole = relayed(data.totals)
  const named = (name: string, page: string | null, only: Partial<Look>, about: ReactNode[]) => (
    <>
      {page ? <a href={page}>{name}</a> : name}
      <small>
        {about.filter(Boolean).map((x, i) => (
          <Fragment key={i}>
            {x}
            {' · '}
          </Fragment>
        ))}
        <a href={toTraffic({ ...look, all: undefined, ...only })} aria-label={t.narrowAria(name)}>
          {t.narrow}
        </a>
      </small>
    </>
  )
  const whose = (o: { id: number; login: string } | null | undefined) =>
    admin && !look.user && o !== undefined && (o ? <a href={toAccount(o.id)}>{o.login || 'ID ' + o.id}</a> : t.ofRelay)
  const more = (n: number) =>
    admin && !look.user && !look.all && n >= FIRST ? (
      <p className="pad dim">
        {t.topOnly(FIRST)} <a href={toTraffic({ ...look, all: true })}>{t.topMore}</a>
      </p>
    ) : null
  return (
    <>
      <Figures m={data.totals} />
      <Charts data={data} look={look} />
      <Numbers data={data} />
      {data.accounts && (
        <Shares
          title={t.byAccount}
          head={t.colAccount}
          list={data.accounts}
          whole={whole}
          row={(a) => ({
            key: a.id,
            name: named(a.login || 'ID ' + a.id, toAccount(a.id), { user: String(a.id) }, [a.name !== a.login && a.name]),
          })}
        >
          {more(data.accounts.length)}
        </Shares>
      )}
      {!look.device && !look.service && (
        <Shares
          title={t.byDevice}
          head={t.colDevice}
          list={data.devices}
          whole={whole}
          row={(d) => ({
            key: d.id,
            name: named(d.name, toDevice(d.id), { device: d.id }, [whose(d.owner), d.removed && t.removed]),
          })}
        >
          {more(data.devices.length)}
        </Shares>
      )}
      {!look.service && (
        <Shares
          title={t.byService}
          head={t.colService}
          list={data.services}
          whole={whole}
          row={(s) => ({
            key: s.id,
            name: named(
              s.name,
              s.removed || admin ? null : toService(s.id),
              { service: s.id },
              [!look.device && s.device && <a href={toDevice(s.device.id)}>{s.device.name}</a>, whose(s.owner), s.removed && t.removed],
            ),
          })}
        >
          {more(data.services.length)}
        </Shares>
      )}
    </>
  )
}

function Glanced({ data }: { data: Traffic }) {
  return (
    <>
      <Chart data={data} way="relay" {...usePicked(data)(relayed)} />
      <Remarks data={data} />
    </>
  )
}

export function Glance({ base, look }: { base: string; look: Look }) {
  const { t } = useMessages(INSIGHT_MESSAGES)
  const { t: shared } = useSharedI18n()
  const { data, error } = useSlot<Traffic>(trafficPath(base, look))
  return (
    <section className="sect">
      <div className="sect-head">
        <h2>{t.glance(look.span)}</h2>
        <a className="btn sm" href={toTraffic(look)}>
          {t.glanceMore}
        </a>
      </div>
      <div className="card pad">
        {data ? <Glanced data={data} /> : <p role="status">{error ?? shared.common.loading}</p>}
        {data && directly(data.totals) > 0 && <p className="dim">{t.glanceDirect(size(directly(data.totals)))}</p>}
      </div>
    </section>
  )
}
