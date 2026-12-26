'use client'
// /admin: dedicated Hub Administrator shell with single-level navigation and
// strict permission separation from /app.
import { useState } from 'react'
import { OPERATOR_MESSAGES } from '@/i18n/operator'
import { useMessages, useSharedI18n } from '@/i18n/use-i18n'
import { useHash } from '@/lib/browser'
import { operatorRoute, type OperatorView } from '@/lib/routes'
import { Frame } from '@/hub/frame'
import { FEW } from '@/hub/pieces'
import { useMe } from '@/hub/store'
import { ShieldIcon } from '@/parts/icons'
import { ALL, AUDIT, ORDERS, OVERVIEW, USERS } from './data'
import { OrdersView } from './orders'
import { AuditView, DevicesView, OverviewView, UsersView } from './views'

const TAB_DEFS: [view: OperatorView, href: string][] = [
  ['overview', '#/'],
  ['users', '#/users'],
  ['orders', '#/orders'],
  ['devices', '#/devices'],
  ['audit', '#/audit'],
]

export function Operator() {
  const { t } = useMessages(OPERATOR_MESSAGES)
  const hash = useHash() ?? ''
  const view = operatorRoute(hash)
  const [depth, setDepth] = useState(FEW)
  const [sold, setSold] = useState(FEW)
  const needs = {
    overview: [OVERVIEW],
    users: [USERS],
    orders: [ORDERS + sold, USERS],
    devices: [ALL],
    audit: [AUDIT + depth, USERS],
  }[view]

  return (
    <Frame
      surface="admin"
      badge={t.roleBadge}
      here={'/admin' + hash}
      defaultTitle={t.pageTitle}
      navLabel={t.navAria}
      title={(me) => (me.admin ? `${t.tabs[view]} · ${t.pageTitle}` : t.notAllowedDocTitle)}
      needs={(me) => (me.admin ? needs : [])}
      tabs={(me) =>
        me.admin
          ? TAB_DEFS.map(([v, href]) => ({ href, text: t.tabs[v], current: v === view }))
          : []
      }
      switchLink={() => ({ href: '/app', text: t.backToConsole, kind: 'account' })}
    >
      {() => (
        <Gate>
          <div className="op-strip" role="note">
            <ShieldIcon className="icon-sm" />
            <span>{t.bannerNote}</span>
          </div>
          {view === 'users' ? (
            <UsersView />
          ) : view === 'orders' ? (
            <OrdersView depth={sold} deepen={setSold} />
          ) : view === 'devices' ? (
            <DevicesView />
          ) : view === 'audit' ? (
            <AuditView depth={depth} deepen={setDepth} />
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
