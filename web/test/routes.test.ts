import assert from 'node:assert/strict'
import { test } from 'node:test'
import { accountRoute, operatorRoute, signin, toDevice, toService } from '../src/lib/routes.ts'

test('addresses of the account console', () => {
  for (const hash of ['', '#', '#/', '#/nothing', '#/admin', '#/admin/users', '#/d', '#/d/', '#/s/'])
    assert.deepEqual(accountRoute(hash), { view: 'list' }, hash)
  assert.deepEqual(accountRoute('#/keys'), { view: 'keys' })
  assert.deepEqual(accountRoute('#/d/d-1'), { view: 'device', id: 'd-1' })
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
  assert.deepEqual(accountRoute(toDevice(id)), { view: 'device', id })
  assert.deepEqual(accountRoute(toService(id)), { view: 'service', id })
})

test('addresses of the operator console', () => {
  for (const hash of ['', '#/', '#/overview', '#/x']) assert.equal(operatorRoute(hash), 'overview')
  for (const view of ['users', 'orders', 'devices', 'audit']) assert.equal(operatorRoute('#/' + view), view)
})

test('signing in comes back to the same place', () => {
  assert.equal(signin('/app#/s/s-1'), '/auth/github?next=%2Fapp%23%2Fs%2Fs-1')
  assert.equal(signin('/link?code=ABCD-EFGH'), '/auth/github?next=%2Flink%3Fcode%3DABCD-EFGH')
  assert.equal(new URL(signin('/admin#/a?b&c=d'), 'http://h').searchParams.get('next'), '/admin#/a?b&c=d')
})
