'use client'
// One device, for whoever has to find out what happened to it. What its services are called and how they
// are shared is here; where they can be reached is not.
import { INSIGHT_MESSAGES } from '@/i18n/insight'
import { OPERATOR_MESSAGES } from '@/i18n/operator'
import { useMessages, useSharedI18n } from '@/i18n/use-i18n'
import { now } from '@/lib/api'
import { ms, num, size, time } from '@/lib/format'
import { expiry, modeOf, presence, protoOf, verdict } from '@/lib/meaning'
import { toAccount, toTraffic } from '@/lib/routes'
import { lately, trafficPath } from '@/lib/traffic'
import type { Happening, Service, Traffic } from '@/lib/types'
import { Events, Machine, Seen } from '@/hub/machine'
import { Back, Blank, Fact, On, Pending, Stale, Table, Title } from '@/hub/pieces'
import { useSlot } from '@/hub/store'
import { Glance } from '@/hub/traffic'
import { ALL, eventsOf, TRAFFIC, type Owned } from './data'

interface Props {
  id: string
  depth: number
  deepen: (depth: number) => void
}

const Owner = ({ of: o }: { of: { id: number; login: string } }) => {
  const { t } = useMessages(OPERATOR_MESSAGES)
  return (
    <>
      {t.deviceOf} <a href={toAccount(o.id)}>{o.login || 'ID ' + o.id}</a>
    </>
  )
}

/** A device that is no longer there leaves its events and its traffic behind, which still says whose it was. */
function Gone({ id, depth, deepen }: Props) {
  const { t } = useMessages(OPERATOR_MESSAGES)
  const { t: insight } = useMessages(INSIGHT_MESSAGES)
  const path = eventsOf(id)
  const events = useSlot<{ events: Happening[] }>(path + depth)
  const traffic = useSlot<Traffic>(trafficPath(TRAFFIC, lately(id, true)))
  const moved = traffic.data?.devices.find((d) => d.id === id)
  if (events.missing && !moved) return <Blank title={t.deviceMissing} text={t.deviceMissingBody} />
  if (!events.data && !events.missing) return <Pending path={path + depth} />
  const name = events.data?.events.find((e) => e.device)?.device?.name ?? moved?.name
  return (
    <>
      <Title
        sub={
          <>
            {moved?.owner && (
              <>
                <Owner of={moved.owner} />
                {' · '}
              </>
            )}
            {insight.removedBody}
          </>
        }
      >
        {name ? insight.removedNamed(name) : insight.removedTitle}
      </Title>
      <Glance base={TRAFFIC} look={lately(id, true)} />
      <Events path={path} depth={depth} deepen={deepen} exact />
    </>
  )
}

function Services({ of }: { of: Service[] }) {
  const { locale, t } = useMessages(OPERATOR_MESSAGES)
  const { t: insight } = useMessages(INSIGHT_MESSAGES)
  return (
    <Table
      name="held"
      heads={[insight.colService, t.devicesColState, t.serviceColWho, t.serviceColMoved]}
      rows={of.map((s) => {
        const v = verdict(s, '', locale)
        return {
          key: s.id,
          cells: [
            <>
              {s.name}
              <small>{protoOf(s.proto)}</small>
            </>,
            <On key="on" tone={v.tone}>
              {v.label}
            </On>,
            modeOf(s.mode, locale)[0],
            <>
              {size(s.traffic.up + s.traffic.down)}
              <small>
                {insight.streamCount(num(s.traffic.streams, locale), s.traffic.streams === 1)}
                {' · '}
                <a href={toTraffic({ service: s.id })} aria-label={insight.narrowAria(s.name)}>
                  {insight.glanceMore}
                </a>
              </small>
            </>,
          ],
        }
      })}
    />
  )
}

export function DeviceView({ id, depth, deepen }: Props) {
  const { locale, t } = useMessages(OPERATOR_MESSAGES)
  const { t: shared } = useSharedI18n()
  const all = useSlot<{ devices: Owned[] }>(ALL).data
  const d = all?.devices.find((d) => d.id === id)
  const back = <Back href="#/devices">{t.tabs.devices}</Back>
  if (!d)
    return (
      <div>
        {back}
        {all ? <Gone id={id} depth={depth} deepen={deepen} /> : <Pending path={ALL} />}
      </div>
    )
  const p = presence(d, now(), locale)
  const end = expiry(d, now(), locale)
  return (
    <div>
      {back}
      <Title
        sub={
          <>
            <On tone={p.tone}>{p.label}</On> <Owner of={d.owner} />
          </>
        }
      >
        {d.name}
      </Title>
      <Stale paths={[ALL]} />
      <div className="card pad">
        <dl className="kv">
          <Fact k={t.devicesColState} more={p.more}>
            {p.label}
          </Fact>
          {!d.facts && <Fact k={t.devicesColSystem} more={d.version && 'whale ' + d.version}>{d.platform || shared.common.notReported}</Fact>}
          <Fact k={t.deviceRtt}>{d.rttMs == null ? shared.common.noData : ms(d.rttMs, locale)}</Fact>
          <Fact k={t.deviceJoined}>{time(d.created)}</Fact>
          <Seen of={d} />
          <Fact k={t.deviceCert} more={end.more} tone={end.tone}>
            {end.value}
          </Fact>
          <Fact k={t.deviceId}>
            <code>{d.id}</code>
          </Fact>
        </dl>
      </div>
      <Machine of={d} />
      <Glance base={TRAFFIC} look={lately(id, false)} />
      <section className="sect">
        <h2>{t.devicesColServices}</h2>
        <div className={d.services.length ? 'card' : 'card pad dim'}>{d.services.length ? <Services of={d.services} /> : t.deviceNoServices}</div>
      </section>
      <Events path={eventsOf(id)} depth={depth} deepen={deepen} exact />
    </div>
  )
}
