'use client'
// /admin: dedicated Hub Administrator shell with single-level navigation and
// strict permission separation from /app.
import { useState } from 'react'
import { OPERATOR_MESSAGES } from '@/i18n/operator'
import { useMessages, useSharedI18n } from '@/i18n/use-i18n'
import { useHash } from '@/lib/browser'
import { operatorRoute, type OperatorRoute } from '@/lib/routes'
import { lately, trafficPath } from '@/lib/traffic'
import { Frame } from '@/hub/frame'
import { FEW } from '@/hub/pieces'
import { useMe, useSlot } from '@/hub/store'
import { TrafficView } from '@/hub/traffic'
import { ChartIcon, GridIcon, ListIcon, ReceiptIcon, ServerIcon, ShieldIcon, UsersIcon } from '@/parts/icons'
import { AccountView } from './account'
import { ALL, AUDIT, devicesOf, eventsOf, ORDERS, OVERVIEW, timelineOf, TRAFFIC, USERS, type Owned, type Users } from './data'
import { DeviceView } from './device'
import { OrdersView } from './orders'
import { OverviewView } from './overview'
import { AuditView, DevicesView, UsersView } from './views'

type Tab = Exclude<OperatorRoute['view'], 'user' | 'device'>

const TAB_DEFS: [view: Tab, href: string, icon: React.ReactNode][] = [
  ['overview', '#/', <GridIcon key="i" />],
  ['users', '#/users', <UsersIcon key="i" />],
  ['devices', '#/devices', <ServerIcon key="i" />],
  ['traffic', '#/traffic', <ChartIcon key="i" />],
  ['orders', '#/orders', <ReceiptIcon key="i" />],
  ['audit', '#/audit', <ListIcon key="i" />],
]

export function Operator() {
  const { t } = useMessages(OPERATOR_MESSAGES)
  const hash = useHash() ?? ''
  const route = operatorRoute(hash)
  const { view } = route
  const tab: Tab = view === 'user' ? 'users' : view === 'device' ? 'devices' : view
  const [depth, setDepth] = useState(FEW)
  const [sold, setSold] = useState(FEW)
  const [told, setTold] = useState(FEW)
  const users = useSlot<Users>(USERS).data?.users
  const devices = useSlot<{ devices: Owned[] }>(ALL).data?.devices
  const device = route.view === 'device' ? devices?.find((d) => d.id === route.id) : undefined
  const name = route.view === 'user' ? users?.find((u) => String(u.id) === route.id)?.login : device?.name

  const needs = ((): string[] => {
    switch (route.view) {
      case 'overview':
        return [OVERVIEW, USERS, AUDIT + FEW, trafficPath(TRAFFIC, { span: 'hour' })]
      case 'users':
        return [USERS]
      case 'orders':
        return [ORDERS + sold, USERS]
      case 'devices':
        return [ALL]
      case 'audit':
        return [AUDIT + depth, USERS]
      case 'traffic':
        // The names of what it is narrowed to, where it moved nothing and so does not say them itself.
        return [trafficPath(TRAFFIC, route.look), ...(route.look.user ? [USERS] : []), ...(route.look.device || route.look.service ? [ALL] : [])]
      case 'user':
        return [USERS, devicesOf(route.id), timelineOf(route.id) + told, trafficPath(TRAFFIC, { span: 'hour', user: route.id })]
      case 'device':
        return [ALL, eventsOf(route.id) + told, trafficPath(TRAFFIC, lately(route.id, !!devices && !device))]
    }
  })()

  return (
    <Frame
      surface="admin"
      badge={t.roleBadge}
      here={'/admin' + hash}
      defaultTitle={t.pageTitle}
      navLabel={t.navAria}
      title={(me) => (me.admin ? `${name ? name + ' · ' : ''}${t.tabs[tab]} · ${t.pageTitle}` : t.notAllowedDocTitle)}
      needs={(me) => (me.admin ? needs : [])}
      tabs={(me) =>
        me.admin
          ? TAB_DEFS.map(([v, href, icon]) => ({ href, text: t.tabs[v], current: v === tab, icon }))
          : []
      }
      aside={(me) =>
        me.admin && (
          <p className="side-note">
            <ShieldIcon />
            <span>{t.bannerNote}</span>
          </p>
        )
      }
      switchLink={() => ({ href: '/app', text: t.backToConsole, kind: 'account' })}
    >
      {() => (
        <Gate>
          {route.view === 'users' ? (
            <UsersView />
          ) : route.view === 'user' ? (
            <AccountView key={route.id} id={route.id} tab={route.tab} depth={told} deepen={setTold} />
          ) : route.view === 'orders' ? (
            <OrdersView depth={sold} deepen={setSold} />
          ) : route.view === 'devices' ? (
            <DevicesView />
          ) : route.view === 'device' ? (
            <DeviceView key={route.id} id={route.id} tab={route.tab} depth={told} deepen={setTold} />
          ) : route.view === 'audit' ? (
            <AuditView depth={depth} deepen={setDepth} />
          ) : route.view === 'traffic' ? (
            <TrafficView
              admin
              base={TRAFFIC}
              look={route.look}
              names={{
                user: (id) => users?.find((u) => String(u.id) === id)?.login,
                device: (id) => devices?.find((d) => d.id === id)?.name,
                service: (id) => devices?.flatMap((d) => d.services).find((s) => s.id === id)?.name,
              }}
            />
          ) : (
            <OverviewView />
          )}
        </Gate>
      )}
    </Frame>
  )
}

function Gate({ children }: { children: React.ReactNode }) {
  const { t } = useMessages(OPERATOR_MESSAGES)
  const { t: shared } = useSharedI18n()
  return useMe().admin ? (
    <div>{children}</div>
  ) : (
    <div className="card blank">
      <h1>{t.gateTitle}</h1>
      <p>{t.gateBody}</p>
      <a className="btn primary" href="/app">
        {shared.plain.openConsole}
      </a>
    </div>
  )
}
