'use client'
// When the account ran out of traffic, and when it had some again.
import { INSIGHT_MESSAGES } from '@/i18n/insight'
import { useMessages } from '@/i18n/use-i18n'
import { time } from '@/lib/format'
import type { Happening } from '@/lib/types'
import { useTold } from '@/hub/machine'
import { Table } from '@/hub/pieces'
import { useSlot } from '@/hub/store'

/** What happened to the account as a whole, and not to one of its devices. */
export const WHOLE = '/api/v1/events?scope=account&limit=50'

/** Says nothing to whoever never ran out. */
export function RanOut() {
  const { t } = useMessages(INSIGHT_MESSAGES)
  const tell = useTold()
  const events = useSlot<{ events: (Happening & { id: string })[] }>(WHOLE).data?.events
  if (!events?.length) return null
  return (
    <section className="sect">
      <h2>{t.ranOut}</h2>
      <p className="lead dim">{t.ranOutLead}</p>
      <div className="card">
        <Table
          name="events short"
          heads={[t.colWhat, t.colDetail, t.colTime]}
          rows={events.map((e) => ({ key: e.id, cells: [...tell(e, false), time(e.at)] }))}
        />
      </div>
    </section>
  )
}
