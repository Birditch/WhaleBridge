'use client'
// /app: personal account workspace (devices, services, traffic, API keys, plan and usage).
// Contains zero operator/admin code, endpoints, or dictionaries.
import { useState } from 'react'
import { ACCOUNT_MESSAGES } from '@/i18n/account'
import { useMessages, useSharedI18n } from '@/i18n/use-i18n'
import { useHash } from '@/lib/browser'
import { size } from '@/lib/format'
import { accountRoute } from '@/lib/routes'
import { lately, trafficPath } from '@/lib/traffic'
import { Frame } from '@/hub/frame'
import { FEW } from '@/hub/pieces'
import { BILLING, DEVICES, eventsOf, TRAFFIC, useDevices, useMe, useSlot } from '@/hub/store'
import { TrafficView } from '@/hub/traffic'
import { CardIcon, ChartIcon, KeyIcon, ServerIcon } from '@/parts/icons'
import { BillingView } from './billing'
import { DeviceView, ListView } from './devices'
import { KEYS, KeysView } from './keys'
import { MeView } from './me'
import { RanOut, WHOLE } from './ranout'
import { ServiceView } from './service'

/** The month's traffic, always in sight beside the page. */
function SideUse() {
  const { t } = useMessages(ACCOUNT_MESSAGES)
  const { usage: u, limits } = useMe()
  const q = limits.quota
  return (
    <a className="side-use" href="#/billing">
      <span>{t.usageTraffic(u.period)}</span>
      <b>{q ? `${size(u.bytes)} / ${size(q)}` : size(u.bytes)}</b>
      {q > 0 && (
        // The line above says the same in words: read out, the bar would only add a number of bytes.
        <meter min={0} max={q} low={q * 0.8} high={q * 0.95} optimum={0} value={Math.min(u.bytes, q)} aria-hidden="true" />
      )}
      {u.spare > 0 && <small>{t.usageSpare(size(u.spare))}</small>}
    </a>
  )
}

export function Account() {
  const { t } = useMessages(ACCOUNT_MESSAGES)
  const { t: shared } = useSharedI18n()
  const hash = useHash() ?? ''
  const route = accountRoute(hash)
  const known = useSlot(DEVICES).data !== null
  const devices = useDevices()
  const item =
    route.view === 'device'
      ? devices.find((d) => d.id === route.id)
      : route.view === 'service'
        ? devices.flatMap((d) => d.services).find((s) => s.id === route.id)
        : undefined
  const [depth, setDepth] = useState(FEW)
  const { view } = route
  const whole = route.view === 'traffic' && !route.look.device && !route.look.service
  const needs = {
    list: [DEVICES],
    service: [DEVICES],
    keys: [KEYS],
    billing: [BILLING],
    me: [],
    // The names of what it is narrowed to.
    traffic: route.view === 'traffic' ? [trafficPath(TRAFFIC, route.look), DEVICES, ...(whole ? [WHOLE] : [])] : [],
    device: route.view === 'device' ? [DEVICES, eventsOf(route.id) + depth, trafficPath(TRAFFIC, lately(route.id, known && !item))] : [],
  }[view]

  return (
    <Frame
      surface="account"
      here={'/app' + hash}
      defaultTitle={shared.frame.consoleTitle}
      title={() => (item ? item.name + ' · ' : '') + t.titles[view]}
      needs={() => needs}
      tabs={() => [
        { href: '#/', text: t.tabDevices, current: view === 'list' || view === 'device' || view === 'service', icon: <ServerIcon /> },
        { href: '#/traffic', text: t.tabTraffic, current: view === 'traffic', icon: <ChartIcon /> },
        { href: '#/keys', text: t.tabKeys, current: view === 'keys', icon: <KeyIcon /> },
        { href: '#/billing', text: t.tabBilling, current: view === 'billing', icon: <CardIcon /> },
      ]}
      aside={() => <SideUse />}
      switchLink={(me) => (me.admin ? { href: '/admin', text: t.adminPortalLink, kind: 'admin' } : null)}
    >
      {() =>
        route.view === 'device' ? (
          <DeviceView key={route.id} id={route.id} tab={route.tab} depth={depth} deepen={setDepth} />
        ) : route.view === 'service' ? (
          <ServiceView key={route.id} id={route.id} />
        ) : route.view === 'keys' ? (
          <KeysView />
        ) : route.view === 'billing' ? (
          <BillingView order={route.order} />
        ) : route.view === 'traffic' ? (
          <>
            <TrafficView
              base={TRAFFIC}
              look={route.look}
              names={{
                device: (id) => devices.find((d) => d.id === id)?.name,
                service: (id) => devices.flatMap((d) => d.services).find((s) => s.id === id)?.name,
              }}
            />
            {whole && <RanOut />}
          </>
        ) : route.view === 'me' ? (
          <MeView />
        ) : (
          <ListView />
        )
      }
    </Frame>
  )
}
