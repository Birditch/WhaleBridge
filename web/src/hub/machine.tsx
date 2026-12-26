'use client'
// What the hub knows of a computer, and what happened to it.
import { useState, type ReactNode } from 'react'
import { INSIGHT_MESSAGES } from '@/i18n/insight'
import { useMessages, useSharedI18n } from '@/i18n/use-i18n'
import { now } from '@/lib/api'
import { eventOf } from '@/lib/events'
import { factLines } from '@/lib/facts'
import { ago, num, time } from '@/lib/format'
import type { Happening, Known, Sighting } from '@/lib/types'
import { Fact, LoadMore, On, Pending, Table } from './pieces'
import { useSlot } from './store'

/** When a computer took its place, last asked the hub for something and last connected to the relay, each with where it was. */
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

/** Everything a computer said of itself, with what was different when it signed in for the first time. */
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

/** As many lines as fit a look; the rest is there for whoever asks. */
const GLANCE = 15

/** A list that shows its first lines, then all it has, then all the hub has. Every line is one thing that happened. */
export function Happened({ path, depth, deepen, lines }: {
  /** Ends in how many to ask for. */
  path: string
  depth: number
  deepen: (depth: number) => void
  /** The table, for as many of the entries as are shown. read says how many came, when all are not in it. */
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

/** An event in words. An administrator also gets the words of the record, which the manual explains. */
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

export function Events({ path, depth, deepen, exact = false }: {
  path: string
  depth: number
  deepen: (depth: number) => void
  exact?: boolean
}) {
  const { t } = useMessages(INSIGHT_MESSAGES)
  const tell = useTold()
  const events = useSlot<{ events: (Happening & { id: string })[] }>(path + depth).data?.events
  return (
    <section className="sect">
      <h2>{t.events}</h2>
      <p className="lead dim">{t.eventsLead}</p>
      <Happened
        path={path}
        depth={depth}
        deepen={deepen}
        lines={(shown) =>
          events
            ? {
                all: events.length,
                table: (
                  <Table
                    name="events"
                    heads={[t.colWhat, t.colDetail, t.colOrigin, t.colTime]}
                    rows={events.slice(0, shown).map((e) => ({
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
