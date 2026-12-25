import assert from 'node:assert/strict'
import { test } from 'node:test'
import { accountRoute, forwarded, operatorRoute, signin, toDevice, toService } from '../src/lib/routes.ts'

test('addresses of the account console', () => {
  for (const hash of ['', '#', '#/', '#/nothing', '#/d', '#/d/', '#/s/']) assert.deepEqual(accountRoute(hash), { view: 'list' }, hash)
  assert.deepEqual(accountRoute('#/keys'), { view: 'keys' })
  assert.deepEqual(accountRoute('#/d/d-1'), { view: 'device', id: 'd-1' })
  assert.deepEqual(accountRoute('#/s/s-1'), { view: 'service', id: 's-1' })
  assert.deepEqual(accountRoute('#/s/%E0%A4%A'), { view: 'service', id: '%E0%A4%A' }, 'a broken encoding does not throw')
})

test('an id survives the way into an address and back', () => {
  const id = 'a/b #?%é'
  assert.deepEqual(accountRoute(toDevice(id)), { view: 'device', id })
  assert.deepEqual(accountRoute(toService(id)), { view: 'service', id })
})

test('addresses of the operator console', () => {
  for (const hash of ['', '#/', '#/overview', '#/x']) assert.equal(operatorRoute(hash), 'overview')
  for (const view of ['users', 'devices', 'audit']) assert.equal(operatorRoute('#/' + view), view)
})

test('the old addresses of the operator console lead to the new page', () => {
  assert.equal(forwarded('#/admin'), '/admin#/')
  assert.equal(forwarded('#/admin/'), '/admin#/')
  assert.equal(forwarded('#/admin/users'), '/admin#/users')
  for (const hash of ['', '#/', '#/administrator', '#/keys', '#/d/admin']) assert.equal(forwarded(hash), null, hash)
})

test('signing in comes back to the same place', () => {
  assert.equal(signin('/app#/s/s-1'), '/auth/github?next=%2Fapp%23%2Fs%2Fs-1')
  assert.equal(signin('/link?code=ABCD-EFGH'), '/auth/github?next=%2Flink%3Fcode%3DABCD-EFGH')
  assert.equal(new URL(signin('/admin#/a?b&c=d'), 'http://h').searchParams.get('next'), '/admin#/a?b&c=d')
})
