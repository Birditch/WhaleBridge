import assert from 'node:assert/strict'
import { test } from 'node:test'
import { installCommand, loginCommand } from '../src/lib/commands.ts'
import { above, same, tidy } from '../src/lib/request.ts'
import type { Request } from '../src/lib/types.ts'

test('a code is read however it was typed', () => {
  for (const v of ['ABCD-EFGH', 'abcdefgh', ' ab cd-ef gh ']) assert.equal(tidy(v), 'ABCD-EFGH')
  assert.equal(tidy('abc'), 'ABC')
  assert.equal(tidy(''), '')
})

test('an approval is asked again when it would mean something else', () => {
  const place = { kind: 'fill' as const, name: 'mac', online: false, services: ['web'], seen: '0123456789abcdef' }
  const q: Request = { code: 'A', name: 'mac', platform: 'p', version: 'v', from: '::1', same_origin: true, expires: '', place }
  assert.ok(same(q, { ...q, from: '10.0.0.1', place: { ...place, online: true } }))
  assert.ok(!same(q, { ...q, place: { ...place, kind: 'takeover' } }))
  assert.ok(!same(q, { ...q, place: { ...place, name: 'other' } }))
  assert.ok(!same(q, { ...q, place: { ...place, services: ['web', 'ssh'] } }))
  assert.ok(!same(q, { ...q, place: undefined, blocked: 'full' }))
  // Another device that happens to look the same is another outcome: the hub names it differently.
  assert.ok(!same(q, { ...q, place: { ...place, seen: 'fedcba9876543210' } }))
})

test('a reason the request itself gives is not said a second time above it', () => {
  const q: Request = { code: 'A', name: 'mac', platform: 'p', version: 'v', from: '::1', same_origin: true, expires: '' }
  const full = '每个账号最多 5 台设备'
  assert.equal(above({ ...q, blocked: full }, full), '')
  assert.equal(above({ ...q, blocked: full }, '账号里的设备有了变化'), '账号里的设备有了变化')
  assert.equal(above({ ...q, place: { kind: 'new', name: 'mac', online: false, services: null } }, full), full)
  assert.equal(above(q, ''), '')
})

test('only another hub has to be named when signing in', () => {
  assert.equal(loginCommand('https://bridge.birditch.net'), 'whale login')
  assert.equal(loginCommand('https://hub.example'), 'whale login --hub https://hub.example')
  assert.equal(installCommand('https://hub.example'), 'curl -fsSL https://hub.example/install.sh | sh')
})
