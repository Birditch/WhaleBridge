import assert from 'node:assert/strict'
import { test } from 'node:test'
import { byPresence, heaviest, spent, todos, troubles, type Spending } from '../src/lib/attention.ts'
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

const GIB = 1024 ** 3
const account = (id: number, login: string, over: Partial<Spending> = {}): Spending => ({
  id,
  login,
  disabled: false,
  bytes: GIB,
  spare: 0,
  limits: { quota: 10 * GIB },
  ...over,
})
const CALM = { slots: 10, limit: 100, waiting: 0 }

test('a month is used up at its limit, unless a pack carries on or there is no limit', () => {
  assert.equal(spent(account(1, 'a', { bytes: 10 * GIB })), true)
  assert.equal(spent(account(1, 'a', { bytes: 10 * GIB - 1 })), false)
  assert.equal(spent(account(1, 'a', { bytes: 12 * GIB, spare: GIB })), false)
  assert.equal(spent(account(1, 'a', { bytes: 12 * GIB, limits: { quota: 0 } })), false)
})

test('a hub where nothing wants doing', () => {
  assert.deepEqual(todos([account(1, 'ann'), account(2, 'bob', { spare: GIB })], CALM), [])
  assert.deepEqual(todos([], { slots: 0, limit: 0, waiting: 0 }), [])
})

test('accounts that ran out or whose plan lapsed lead to their pages, the worst first', () => {
  const found = todos(
    [
      account(1, 'ann', { lapsed: 'pro' }),
      account(2, 'bob', { bytes: 10 * GIB }),
      account(3, 'cat', { bytes: 10 * GIB, lapsed: 'pro' }),
      account(4, 'off', { bytes: 10 * GIB, lapsed: 'pro', disabled: true }),
    ],
    CALM,
  )
  assert.deepEqual(
    found.map((t) => [t.tone, t.kind, t.who, t.href]),
    [
      ['err', 'quota', 'bob', '#/u/2'],
      ['err', 'quota', 'cat', '#/u/3'],
      ['warn', 'lapsed', 'ann', '#/u/1'],
      ['warn', 'lapsed', 'cat', '#/u/3'],
    ],
  )
  assert.equal(new Set(found.map((t) => t.key)).size, found.length)
})

test('a relay that is nearly full, full, or has a queue', () => {
  const said = (load: typeof CALM) => todos([], load).map((t) => [t.tone, t.kind, t.n])
  assert.deepEqual(said({ slots: 89, limit: 100, waiting: 0 }), [])
  assert.deepEqual(said({ slots: 90, limit: 100, waiting: 0 }), [['warn', 'slots', 90]])
  assert.deepEqual(said({ slots: 100, limit: 100, waiting: 3 }), [
    ['err', 'slots', 100],
    ['warn', 'waiting', 3],
  ])
  assert.deepEqual(said({ slots: 5, limit: 0, waiting: 0 }), [])
})

test('the accounts that moved the most', () => {
  const users = [account(1, 'ann', { bytes: 5 }), account(2, 'bob', { bytes: 0 }), account(3, 'cat', { bytes: 9 }), account(4, 'abe', { bytes: 5 })]
  assert.deepEqual(heaviest(users, 5).map((u) => u.login), ['cat', 'abe', 'ann'])
  assert.deepEqual(heaviest(users, 1).map((u) => u.login), ['cat'])
  assert.equal(users[0]?.login, 'ann')
})
