import assert from 'node:assert/strict'
import { test } from 'node:test'
import { aboutOf } from '../src/lib/audit.ts'

test('a record says which account, device or service it is about', () => {
  assert.deepEqual(aboutOf('user.disable', '2001'), { what: 'account', id: 2001 })
  assert.deepEqual(aboutOf('user.export', '2001'), { what: 'account', id: 2001 })
  assert.deepEqual(aboutOf('admin.lookup', '2001'), { what: 'account', id: 2001 })
  assert.deepEqual(aboutOf('user.pack', '2001 53687091200'), { what: 'account', id: 2001, bytes: 53687091200 })
  assert.deepEqual(aboutOf('user.pack.delete', '2001 pk00112233'), { what: 'account', id: 2001 })
  assert.deepEqual(aboutOf('user.device_pack', '2001 5'), { what: 'account', id: 2001, devices: 5 })
  assert.deepEqual(aboutOf('user.device_pack.delete', '2001 dp00112233'), { what: 'account', id: 2001 })
  assert.deepEqual(aboutOf('device.rename', 'd-1'), { what: 'device', id: 'd-1' })
  assert.deepEqual(aboutOf('service.mode.public', 's-1'), { what: 'service', id: 's-1' })
})

test('anything else is about what it says', () => {
  for (const [action, subject] of [
    ['login', 'alice'],
    ['login', '2001'],
    ['key.create', 'k-1'],
    ['order.paid', 'wb2026 plus 19.80'],
    ['user.unheard', 'of'],
    ['device.enrol', ''],
  ] as const)
    assert.deepEqual(aboutOf(action, subject), { what: 'text', text: subject }, action)
})
