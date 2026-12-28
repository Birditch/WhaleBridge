import assert from 'node:assert/strict'
import { test } from 'node:test'
import {
  alone, bytesOf, channelOf, differing, endOf, GIB, inUnit, limitName, LIMITS, limitValue, MIB, money, orderState, orderTitle, readLimits,
  sameLimits, times, type Limit,
} from '../src/lib/billing.ts'
import { day } from '../src/lib/format.ts'
import type { Limits } from '../src/lib/types.ts'

const base: Limits = { devices: 5, services: 8, keys: 10, streams: 32, quota: 5 * GIB, rate: 0 }
const plus = { id: 'plus', name: '进阶版', note: '', price: '9.90', limits: { ...base, devices: 10, quota: 50 * GIB } }

test('months are multiplied in fen, not in fractions of a yuan', () => {
  assert.equal(times('9.90', 1), '9.90')
  assert.equal(times('9.90', 3), '29.70') // 9.9 * 3 is 29.700000000000003
  assert.equal(times('0.07', 3), '0.21')
  assert.equal(times('19.80', 36), '712.80')
  assert.equal(times('5', 2), '10.00')
  assert.equal(times('1.5', 1), '1.50')
  assert.equal(times('99999.99', 36), '3599999.64')
  for (const odd of ['', 'free', '1.234', '-1', '1e3']) assert.equal(times(odd, 2), odd)
  assert.equal(money('9.90'), '9.90 元')
  assert.equal(money('9.90', 'en'), '¥9.90')
})

test('limits are said in units, and zero is said to be no limit', () => {
  assert.equal(limitValue('devices', 10), '10 台')
  assert.equal(limitValue('quota', 50 * GIB), '50.0 GiB')
  assert.equal(limitValue('quota', 0), '不限')
  assert.equal(limitValue('rate', 10 * MIB), '10.0 MiB/秒')
  assert.equal(limitValue('rate', 0), '不单独限速')
  assert.equal(limitValue('devices', 10, 'en'), '10')
  assert.equal(limitValue('quota', 0, 'en'), 'Unlimited')
  for (const k of LIMITS) {
    assert.ok(limitName(k))
    assert.ok(!/[\u4e00-\u9fff]/.test(limitName(k, 'en') + limitValue(k, 0, 'en') + limitValue(k, 4096, 'en')), k)
  }
})

test('a plan is compared with what everybody has', () => {
  assert.deepEqual(differing(plus.limits, base), ['devices', 'quota'])
  assert.deepEqual(differing(base, base), [])
})

test('what was set for one account alone is told apart from its plan', () => {
  const held = { id: 'plus', name: '进阶版' }
  assert.deepEqual(alone({ base, plans: [plus], plan: null, limits: base }), [])
  assert.deepEqual(alone({ base, plans: [plus], plan: held, limits: plus.limits }), [])
  assert.deepEqual(alone({ base, plans: [plus], plan: held, limits: { ...plus.limits, devices: 20 } }), ['devices'])
  assert.deepEqual(alone({ base, plans: [plus], plan: held, limits: { ...plus.limits, devices: 15 }, extraDevices: 5 }), [])
  assert.deepEqual(alone({ base, plans: [plus], plan: null, limits: { ...base, rate: MIB } }), ['rate'])
})

test('ways of paying go by the names people know', () => {
  assert.equal(channelOf('alipay'), '支付宝')
  assert.equal(channelOf('wxpay', 'en'), 'WeChat Pay')
  for (const other of ['usdt', 'constructor']) assert.equal(channelOf(other), other)
})

test('orders', () => {
  assert.deepEqual(orderState('paid'), { tone: 'ok', label: '已付款' })
  assert.deepEqual(orderState('pending'), { tone: 'warn', label: '待付款' })
  assert.equal(orderState('pending', 'en').label, 'Not paid yet')
  assert.deepEqual(orderState('cancelled'), { tone: 'off', label: '已取消' })
  assert.equal(orderState('cancelled', 'en').label, 'Cancelled')
  assert.equal(orderState('refunded').label, 'refunded')
  const plan = { kind: 'plan', title: '进阶版 2 个月', months: 2 }
  assert.equal(orderTitle(plan), '进阶版 2 个月')
  assert.equal(orderTitle(plan, 'en'), '进阶版, 2 months')
  assert.equal(orderTitle({ kind: 'plan', title: 'Plus 1 个月', months: 1 }, 'en'), 'Plus, 1 month')
  assert.equal(orderTitle({ kind: 'devices', title: '+5 台设备 2 年', months: 2, years: 2 }, 'en'), '+5 台设备, 2 years')
  assert.equal(orderTitle({ kind: 'devices', title: '+5 台设备 1 年', months: 1, years: 1 }, 'en'), '+5 台设备, 1 year')
  assert.equal(orderTitle({ kind: 'pack', title: '50 GB', months: 1 }, 'en'), '50 GB')
})

test('a size survives being edited', () => {
  assert.equal(bytesOf('50', GIB), 50 * GIB)
  assert.equal(bytesOf(' 0.5 ', GIB), GIB / 2)
  assert.equal(bytesOf('0', GIB), 0)
  for (const odd of ['', 'x', '-1', '1e3', '1,5', '.5', '99999999999']) assert.equal(bytesOf(odd, GIB), null, odd)
  for (const bytes of [1, 1_000_000_000, 5 * GIB, GIB + 1, 3 * 1024 ** 5 + 7]) assert.equal(bytesOf(inUnit(bytes, GIB), GIB), bytes)
  assert.equal(bytesOf(inUnit(4096, MIB), MIB), 4096)
})

test('what ends on a day holds through it', () => {
  const end = endOf('2027-03-26') ?? ''
  assert.equal(day(end), '2027-03-26')
  assert.ok(Date.parse(end) - new Date(2027, 2, 26).getTime() > 86_390_000)
  for (const odd of ['', '2027', 'tomorrow']) assert.equal(endOf(odd), null)
})

test('limits typed for one account: empty is not set, and no limit has to be asked for', () => {
  const read = (typed: Partial<Record<Limit, string>>, free: Limit[] = []) => readLimits((k) => typed[k] ?? '', (k) => free.includes(k))
  assert.deepEqual(read({}), { limits: {} })
  assert.deepEqual(read({ devices: ' 20 ', quota: '1.5', rate: '10' }), { limits: { devices: 20, quota: 1.5 * GIB, rate: 10 * MIB } })
  assert.deepEqual(read({}, ['quota', 'rate']), { limits: { quota: 0, rate: 0 } })
  assert.deepEqual(read({ quota: 'left over' }, ['quota']), { limits: { quota: 0 } })
  const wrong: [Limit, string[]][] = [
    ['devices', ['0', '1001', '2.5', '-1', 'x']],
    ['services', ['65']],
    ['keys', ['101']],
    ['streams', ['4097']],
    ['quota', ['0', '-1', 'x']], // 0 would lift the limit, which has a box of its own
    ['rate', ['0', '0.001']],
  ]
  for (const [k, values] of wrong) for (const v of values) assert.deepEqual(read({ [k]: v }), { wrong: k }, `${k} ${v}`)
  assert.ok(sameLimits({ devices: 1 }, { devices: 1 }))
  assert.ok(!sameLimits({ quota: 0 }, {}))
})
