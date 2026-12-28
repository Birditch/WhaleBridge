'use client'
// /app: personal account workspace (devices, services, traffic, API keys, plan & usage shop).
// Contains zero operator/admin code, endpoints, or dictionaries.
import { useState } from 'react'
import { ACCOUNT_MESSAGES } from '@/i18n/account'
import { useMessages, useSharedI18n } from '@/i18n/use-i18n'
import { now } from '@/lib/api'
import { useHash, useOrigin } from '@/lib/browser'
import { loginCommand } from '@/lib/commands'
import { size } from '@/lib/format'
import { presence, verdict } from '@/lib/meaning'
import { accountRoute, toDevice, toService } from '@/lib/routes'
import { lately, trafficPath } from '@/lib/traffic'
import { Frame } from '@/hub/frame'
import type { PaletteItem } from '@/hub/palette'
import { FEW } from '@/hub/pieces'
import { BILLING, DEVICES, eventsOf, TRAFFIC, useDevices, useMe, useSlot } from '@/hub/store'
import { TrafficView } from '@/hub/traffic'
import { BookIcon, CardIcon, ChartIcon, KeyIcon, LayersIcon, ServerIcon, UserIcon } from '@/parts/icons'
import { BillingView } from './billing'
import { DeviceView, ListView } from './devices'
import { KEYS, KeysView } from './keys'
import { MeView } from './me'
import { RanOut, WHOLE } from './ranout'
import { ServiceView } from './service'

/** The month's traffic with exact percentage, always in sight beside the page. */
function SideUse() {
  const { t } = useMessages(ACCOUNT_MESSAGES)
  const { usage: u, limits } = useMe()
  const q = limits.quota
  const pct = q > 0 ? Math.min(100, Math.round((u.bytes / q) * 100)) : 0
  return (
    <a className="side-use" href="#/billing">
      <div className="side-use-head">
        <span>{t.usageTraffic(u.period)}</span>
        {q > 0 && <span className={pct >= 95 ? 'pill err' : pct >= 80 ? 'pill warn' : 'pill acc'}>{pct}%</span>}
      </div>
      <b>{q ? `${size(u.bytes)} / ${size(q)}` : size(u.bytes)}</b>
      {q > 0 && (
        <meter min={0} max={q} low={q * 0.8} high={q * 0.95} optimum={0} value={Math.min(u.bytes, q)} aria-hidden="true" />
      )}
      {u.spare > 0 && <small>{t.usageSpare(size(u.spare))}</small>}
    </a>
  )
}

export function Account() {
  const { locale, t } = useMessages(ACCOUNT_MESSAGES)
  const { t: shared } = useSharedI18n()
  const hash = useHash() ?? ''
  const origin = useOrigin()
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
    traffic: route.view === 'traffic' ? [trafficPath(TRAFFIC, route.look), DEVICES, ...(whole ? [WHOLE] : [])] : [],
    device: route.view === 'device' ? [DEVICES, eventsOf(route.id) + depth, trafficPath(TRAFFIC, lately(route.id, known && !item))] : [],
  }[view]

  const palette = (): PaletteItem[] => {
    const signin = loginCommand(origin)
    const pages: PaletteItem[] = [
      { id: 'p-dev', group: shared.palette.groupPages, title: t.tabDevices, href: '#/', icon: <ServerIcon className="icon-sm" />, keywords: 'devices services home 首页 设备 服务' },
      { id: 'p-traffic', group: shared.palette.groupPages, title: t.tabTraffic, href: '#/traffic', icon: <ChartIcon className="icon-sm" />, keywords: 'traffic bandwidth 流量 图表' },
      { id: 'p-keys', group: shared.palette.groupPages, title: t.tabKeys, href: '#/keys', icon: <KeyIcon className="icon-sm" />, keywords: 'api keys tokens 密钥' },
      { id: 'p-billing', group: shared.palette.groupPages, title: t.tabBilling, href: '#/billing', icon: <CardIcon className="icon-sm" />, keywords: 'billing plan quota pack devices 套餐 用量 购买 流量包 设备扩容' },
      { id: 'p-me', group: shared.palette.groupPages, title: t.titles.me, href: '#/me', icon: <UserIcon className="icon-sm" />, keywords: 'profile account github 账号 个人' },
      { id: 'p-guide', group: shared.palette.groupPages, title: shared.common.guideLink, href: '/guide', icon: <BookIcon className="icon-sm" />, keywords: 'guide docs help 使用方法 文档' },
    ]
    const devItems: PaletteItem[] = devices.map((d) => {
      const p = presence(d, now(), locale)
      return {
        id: 'd-' + d.id,
        group: t.paletteDevices,
        title: d.name,
        subtitle: [d.platform, d.version && 'whale ' + d.version, `${d.services.length} services`].filter(Boolean).join(' · '),
        badge: p.label,
        tone: p.tone,
        href: toDevice(d.id),
        icon: <ServerIcon className="icon-sm" />,
        keywords: `${d.id} ${d.platform}`,
      }
    })
    const svcItems: PaletteItem[] = devices.flatMap((d) =>
      d.services.map((s) => {
        const v = verdict(s, signin, locale)
        return {
          id: 's-' + s.id,
          group: t.paletteServices,
          title: `${d.name} / ${s.name}`,
          subtitle: `${s.proto.toUpperCase()} · ${s.mode}`,
          badge: v.label,
          tone: v.tone,
          href: toService(s.id),
          icon: <LayersIcon className="icon-sm" />,
          keywords: `${s.id} ${s.proto} ${s.mode} ${d.name} ${s.name}`,
        }
      }),
    )
    return [...pages, ...devItems, ...svcItems]
  }

  return (
    <Frame
      surface="account"
      here={'/app' + hash}
      defaultTitle={shared.frame.consoleTitle}
      title={() => (item ? item.name + ' · ' : '') + t.titles[view]}
      needs={() => needs}
      palette={palette}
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
