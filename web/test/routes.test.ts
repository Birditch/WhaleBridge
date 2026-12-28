import assert from 'node:assert/strict'
import { test } from 'node:test'
import { accountRoute, operatorRoute, signin, toAccount, toDevice, toService, toTraffic } from '../src/lib/routes.ts'

test('addresses of the account console', () => {
  for (const hash of ['', '#', '#/', '#/nothing', '#/admin', '#/admin/users', '#/d', '#/d/', '#/s/'])
    assert.deepEqual(accountRoute(hash), { view: 'list' }, hash)
  assert.deepEqual(accountRoute('#/keys'), { view: 'keys' })
  assert.deepEqual(accountRoute('#/d/d-1'), { view: 'device', id: 'd-1', tab: 'overview' })
  assert.deepEqual(accountRoute('#/s/s-1'), { view: 'service', id: 's-1' })
  assert.deepEqual(accountRoute('#/s/%E0%A4%A'), { view: 'service', id: '%E0%A4%A' }, 'a broken encoding does not throw')
})

test('coming back from paying brings the number of the order', () => {
  assert.deepEqual(accountRoute('#/billing'), { view: 'billing' })
  assert.deepEqual(accountRoute('#/billing/'), { view: 'billing' })
  assert.deepEqual(accountRoute('#/billing?order=wb20261226031500a1b2c3d4e5'), { view: 'billing', order: 'wb20261226031500a1b2c3d4e5' })
  for (const hash of ['#/billing?', '#/billing?order=', '#/billing?x=1']) assert.deepEqual(accountRoute(hash), { view: 'billing' }, hash)
  assert.deepEqual(accountRoute('#/billings'), { view: 'list' })
  // Whoever has to sign in first comes back to the same order.
  const next = new URL(signin('/app#/billing?order=wb1'), 'http://h').searchParams.get('next') ?? ''
  assert.deepEqual(accountRoute(new URL(next, 'http://h').hash), { view: 'billing', order: 'wb1' })
})

test('an id survives the way into an address and back', () => {
  const id = 'a/b #?%é'
  assert.deepEqual(accountRoute(toDevice(id)), { view: 'device', id, tab: 'overview' })
  assert.deepEqual(accountRoute(toService(id)), { view: 'service', id })
})

test('a look at traffic survives the way into an address and back', () => {
  for (const look of [
    { span: 'hour' },
    { span: 'day' },
    { span: 'hour', day: '2026-12-20' },
    { span: 'day', user: '2001', device: 'd-1' },
    { span: 'hour', service: 'a/b #?%é&x=1', all: true },
  ] as const) {
    assert.deepEqual(accountRoute(toTraffic(look)), { view: 'traffic', look })
    assert.deepEqual(operatorRoute(toTraffic(look)), { view: 'traffic', look })
  }
  assert.equal(toTraffic({}), '#/traffic')
})

test('an address that asks for traffic that cannot be asks for the last day', () => {
  for (const q of ['span=week', 'day=2026-02-31', 'day=yesterday', 'user=alice', 'user=-1', 'device='])
    assert.deepEqual(accountRoute('#/traffic?' + q), { view: 'traffic', look: { span: 'hour' } }, q)
})

test('addresses of the operator console', () => {
  for (const hash of ['', '#/', '#/overview', '#/x', '#/u/', '#/u/alice', '#/d/']) assert.deepEqual(operatorRoute(hash), { view: 'overview' }, hash)
  for (const view of ['users', 'orders', 'devices', 'audit']) assert.deepEqual(operatorRoute('#/' + view), { view })
  assert.deepEqual(operatorRoute(toAccount(2001)), { view: 'user', id: '2001', tab: 'overview' })
  assert.deepEqual(operatorRoute(toDevice('d-1')), { view: 'device', id: 'd-1', tab: 'overview' })
  assert.deepEqual(accountRoute(toAccount(2001)), { view: 'list' }, 'no page of the account console')
  assert.deepEqual(accountRoute('#/me'), { view: 'me' })
})

test('signing in comes back to the same place', () => {
  assert.equal(signin('/app#/s/s-1'), '/auth/github?next=%2Fapp%23%2Fs%2Fs-1')
  assert.equal(signin('/link?code=ABCD-EFGH'), '/auth/github?next=%2Flink%3Fcode%3DABCD-EFGH')
  assert.equal(new URL(signin('/admin#/a?b&c=d'), 'http://h').searchParams.get('next'), '/admin#/a?b&c=d')
})

test('the pages inside a device and inside an account have addresses of their own', () => {
  assert.equal(toDevice('d-1'), '#/d/d-1')
  assert.equal(toDevice('d-1', 'overview'), '#/d/d-1', 'the first page is the plain address')
  assert.equal(toDevice('d-1', 'events'), '#/d/d-1/events')
  for (const tab of ['overview', 'machine', 'events', 'settings'] as const)
    assert.deepEqual(accountRoute(toDevice('a/b #?%é', tab)), { view: 'device', id: 'a/b #?%é', tab })
  for (const tab of ['overview', 'devices', 'events', 'more'] as const)
    assert.deepEqual(operatorRoute(toAccount(2001, tab)), { view: 'user', id: '2001', tab })
  // A page that is not there is the first one, and an administrator has no settings of a device.
  assert.deepEqual(accountRoute('#/d/d-1/nothing'), { view: 'device', id: 'd-1', tab: 'overview' })
  assert.deepEqual(operatorRoute('#/d/d-1/settings'), { view: 'device', id: 'd-1', tab: 'overview' })
  assert.deepEqual(operatorRoute('#/d/d-1/events'), { view: 'device', id: 'd-1', tab: 'events' })
  assert.deepEqual(operatorRoute('#/u/2001/__proto__'), { view: 'user', id: '2001', tab: 'overview' })
})
