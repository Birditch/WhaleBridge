'use client'
// /app: the devices, services and keys of one account.
import { useEffect } from 'react'
import { useHash } from '@/lib/browser'
import { accountRoute, forwarded } from '@/lib/routes'
import { Frame } from '@/hub/frame'
import { DEVICES, useDevices } from '@/hub/store'
import { DeviceView, ListView } from './devices'
import { KEYS, KeysView } from './keys'
import { ServiceView } from './service'

const TITLE = { list: '设备与服务', device: '设备', service: '服务', keys: 'API 密钥' }

export function Account() {
  const hash = useHash() ?? ''
  const elsewhere = forwarded(hash)
  useEffect(() => {
    if (elsewhere) location.replace(elsewhere)
  }, [elsewhere])
  const route = accountRoute(hash)
  const devices = useDevices()
  const item =
    route.view === 'device'
      ? devices.find((d) => d.id === route.id)
      : route.view === 'service'
        ? devices.flatMap((d) => d.services).find((s) => s.id === route.id)
        : undefined
  const keys = route.view === 'keys'

  return (
    <Frame
      here={elsewhere ?? '/app' + hash}
      title={() => (item ? item.name + ' · ' : '') + TITLE[route.view]}
      needs={() => (elsewhere ? [] : keys ? [KEYS] : [DEVICES])}
      tabs={(me) => [
        { href: '#/', text: '设备与服务', current: !keys },
        { href: '#/keys', text: 'API 密钥', current: keys },
        ...(me.admin ? [{ href: '/admin', text: '中继管理', current: false }] : []),
      ]}
    >
      {() =>
        elsewhere ? (
          <p role="status">正在打开中继管理…</p>
        ) : route.view === 'device' ? (
          <DeviceView key={route.id} id={route.id} />
        ) : route.view === 'service' ? (
          <ServiceView key={route.id} id={route.id} />
        ) : route.view === 'keys' ? (
          <KeysView />
        ) : (
          <ListView />
        )
      }
    </Frame>
  )
}
