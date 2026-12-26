import assert from 'node:assert/strict'
import { test } from 'node:test'
import { direct, expiry, modeOf, offers, presence, protoOf, reach, verdict } from '../src/lib/meaning.ts'

const NOW = Date.parse('2026-12-24T12:00:00Z')
const device = { id: 'd-1', name: 'office-mac' }
const judged = (state: string) => verdict({ state, name: 'web', device }, 'whale login')

test('every state of the API has a verdict of its own', () => {
  const tones = {
    ready: 'ok', target_down: 'err', not_served: 'warn', device_offline: 'off',
    new: 'off', no_slots: 'warn', paused: 'pause', quota: 'err',
  }
  const labels = new Set<string>()
  for (const [state, tone] of Object.entries(tones)) {
    const v = judged(state)
    assert.equal(v.tone, tone, state)
    assert.ok(v.text)
    labels.add(v.label)
  }
  assert.equal(labels.size, Object.keys(tones).length)
})

test('a verdict says what to run, where something can be run', () => {
  assert.equal(judged('target_down').command, 'whale service update web --target 端口')
  assert.equal(judged('device_offline').command, 'whale status')
  assert.equal(judged('new').command, 'whale login')
  assert.equal(judged('ready').command, undefined)
})

test('a state from a newer hub is shown as it is', () => {
  for (const state of ['melting', 'constructor', '__proto__'])
    assert.deepEqual([judged(state).tone, judged(state).label], ['off', `未知状态（${state}）`])
})

test('modes and protocols, known and not', () => {
  assert.equal(modeOf('login')[0], '登录后访问')
  assert.deepEqual(modeOf('other'), ['other', ''])
  assert.equal(protoOf('ws'), 'WebSocket')
  assert.equal(protoOf('quic'), 'quic')
  assert.deepEqual(offers({ proto: 'http', mode: 'login' }), ['private', 'login', 'public'])
  assert.deepEqual(offers({ proto: 'quic', mode: 'private' }), ['private'])
  assert.equal(protoOf('udp'), 'UDP')
  assert.deepEqual(offers({ proto: 'udp', mode: 'private' }), ['private'])
})

test('direct connections are counted in computers, and a hub that does not say has none', () => {
  assert.equal(direct(2)[0], '2 台电脑')
  assert.match(direct(2)[1], /不经过中继/)
  assert.equal(direct(1234)[0], '1,234 台电脑')
  for (const none of [0, undefined, Number.NaN, -1]) assert.equal(direct(none)[0], '没有')
  assert.notEqual(direct(0)[1], direct(1)[1])
})

test('reach', () => {
  const devices = [device, { id: 'd-2', name: 'laptop' }]
  assert.equal(reach({ allow: [], device }, devices), '账号里的全部设备')
  assert.equal(reach({ allow: ['d-2', 'd-9'], device }, devices), '只限 laptop、d-9')
  assert.equal(reach({ allow: ['d-1', 'd-2'], device }, devices), '只限 laptop')
  assert.equal(reach({ allow: ['d-1'], device }, devices), '其他设备都不能连接')
})

test('presence', () => {
  const d = { vacant: false, online: true, since: '2026-12-24T10:00:00Z', seen: null }
  assert.deepEqual(presence(d, NOW), { tone: 'ok', label: '在线', more: '已连接 2 小时' })
  assert.equal(presence({ ...d, online: false }, NOW).more, '最后在线：2 小时前')
  assert.equal(presence({ ...d, online: false, since: null }, NOW).more, '登记后还没有连接过')
  assert.equal(presence({ ...d, vacant: true }, NOW).label, '没有机器登录')
})

test('expiry warns in the last week', () => {
  const end = (expires: string | null, vacant = false) => expiry({ expires, vacant }, NOW)
  assert.equal(end('2027-12-24T12:00:00Z').tone, undefined)
  assert.equal(end('2026-12-27T13:00:00Z').tone, 'warn')
  assert.match(end('2026-12-27T13:00:00Z').more ?? '', /^3 天后到期/)
  assert.match(end('2026-12-24T18:00:00Z').more ?? '', /^今天到期/)
  assert.equal(end('2026-12-23T12:00:00Z').tone, 'err')
  assert.deepEqual(end(null), { value: '没有有效证书' })
  assert.deepEqual(end('2027-12-24T12:00:00Z', true), { value: '没有有效证书' })
})
