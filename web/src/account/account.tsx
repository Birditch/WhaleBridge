'use client'
// /app: personal account workspace (devices, services, API keys, plan and usage).
// Contains zero operator/admin code, endpoints, or dictionaries.
import { ACCOUNT_MESSAGES } from '@/i18n/account'
import { useMessages, useSharedI18n } from '@/i18n/use-i18n'
import { useHash } from '@/lib/browser'
import { accountRoute } from '@/lib/routes'
import { Frame } from '@/hub/frame'
import { BILLING, DEVICES, useDevices } from '@/hub/store'
import { BillingView } from './billing'
import { DeviceView, ListView } from './devices'
import { KEYS, KeysView } from './keys'
import { ServiceView } from './service'

export function Account() {
  const { t } = useMessages(ACCOUNT_MESSAGES)
  const { t: shared } = useSharedI18n()
  const hash = useHash() ?? ''
  const route = accountRoute(hash)
  const devices = useDevices()
  const item =
    route.view === 'device'
      ? devices.find((d) => d.id === route.id)
      : route.view === 'service'
        ? devices.flatMap((d) => d.services).find((s) => s.id === route.id)
        : undefined
  const keys = route.view === 'keys'
  const billing = route.view === 'billing'

  return (
    <Frame
      surface="account"
      here={'/app' + hash}
      defaultTitle={shared.frame.consoleTitle}
      title={() => (item ? item.name + ' · ' : '') + t.titles[route.view]}
      needs={() => (keys ? [KEYS] : billing ? [BILLING] : [DEVICES])}
      tabs={() => [
        { href: '#/', text: t.tabDevices, current: !keys && !billing },
        { href: '#/keys', text: t.tabKeys, current: keys },
        { href: '#/billing', text: t.tabBilling, current: billing },
      ]}
      switchLink={(me) => (me.admin ? { href: '/admin', text: t.adminPortalLink, kind: 'admin' } : null)}
    >
      {() =>
        route.view === 'device' ? (
          <DeviceView key={route.id} id={route.id} />
        ) : route.view === 'service' ? (
          <ServiceView key={route.id} id={route.id} />
        ) : route.view === 'keys' ? (
          <KeysView />
        ) : route.view === 'billing' ? (
          <BillingView order={route.order} />
        ) : (
          <ListView />
        )
      }
    </Frame>
  )
}
