import assert from 'node:assert/strict'
import { test } from 'node:test'
import { byPresence, troubles } from '../src/lib/attention.ts'
import type { Device, Service } from '../src/lib/types.ts'

const NOW = Date.parse('2026-12-28T12:00:00Z')
const DAY = 86400000
const at = (ms: number) => new Date(ms).toISOString()

const device = (name: string, over: Partial<Device> = {}): Device => ({
  id: 'd-' + name,
  name,
  online: true,
  vacant: false,
  created: at(NOW - 30 * DAY),
  expires: at(NOW + 300 * DAY),
  since: at(NOW - 600000),
  seen: at(NOW),
  platform: 'linux/amd64',
  version: '0.7.0',
  rttMs: 4,
  services: [],
  facts: null,
  first: null,
  enrolled: null,
  called: null,
  linked: null,
  ...over,
})

const service = (on: Device, name: string, state: string): Service =>
  ({ id: 's-' + on.name + '-' + name, name, state, paused: state === 'paused', device: { id: on.id, name: on.name } }) as Service

const serving = (name: string, states: Record<string, string>, over: Partial<Device> = {}): Device => {
  const d = device(name, over)
  d.services = Object.entries(states).map(([n, state]) => service(d, n, state))
  return d
}

const said = (devices: Device[]) => troubles(devices, 'whale login', NOW).map((t) => [t.tone, t.where, t.what])

test('an account where everything works has nothing to look at', () => {
  assert.deepEqual(said([serving('mac', { web: 'ready', ssh: 'ready' }), device('idle')]), [])
})

test('a service that cannot be reached is named with its device, the worst first', () => {
  const mac = serving('mac', { backup: 'not_served', web: 'ready', api: 'target_down', full: 'quota' })
  assert.deepEqual(said([mac]), [
    ['err', 'mac / api', '目标没有在运行'],
    ['err', 'mac / full', '本月流量已用完'],
    ['warn', 'mac / backup', '设备没有接出它'],
  ])
  const [first] = troubles([mac], 'whale login', NOW)
  assert.equal(first?.href, '#/s/s-mac-api')
  assert.equal(first?.device, 'd-mac')
})

test('what somebody chose is no trouble: a device switched off, a service paused', () => {
  const off = serving('nas', { files: 'device_offline' }, { online: false })
  const mac = serving('mac', { game: 'paused', fresh: 'new' })
  assert.deepEqual(said([off, mac]), [])
})

test('a device nobody is signed in on is said once, whatever it served', () => {
  const old = serving('old', { rdp: 'target_down', notes: 'new' }, { vacant: true, online: false, expires: null })
  const found = troubles([old], 'whale login', NOW)
  assert.deepEqual(found.map((t) => [t.tone, t.where, t.what, t.href]), [['warn', 'old', '没有机器登录', '#/d/d-old']])
})

test('a certificate that ran out or is about to is the device\'s trouble', () => {
  const soon = device('soon', { expires: at(NOW + 3 * DAY) })
  const gone = device('gone', { expires: at(NOW - DAY) })
  assert.deepEqual(said([soon, gone, device('fine')]), [
    ['err', 'gone', '证书已过期'],
    ['warn', 'soon', '证书快到期了'],
  ])
  assert.deepEqual(
    troubles([soon, gone], 'whale login', NOW, 'en').map((t) => t.what),
    ['Certificate expired', 'Certificate expires soon'],
  )
})

test('devices that are connected come first, those without a machine last, then by name', () => {
  const list = [
    device('zeta', { online: false }),
    device('old', { online: false, vacant: true }),
    device('beta'),
    device('alpha', { online: false }),
    device('gamma'),
  ]
  assert.deepEqual(list.sort(byPresence).map((d) => d.name), ['beta', 'gamma', 'alpha', 'zeta', 'old'])
})
