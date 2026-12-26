import assert from 'node:assert/strict'
import { test } from 'node:test'
import { busiest, dayAfter, directly, marks, partly, relayed, scale, stretchName, trafficPath, unfinished, unkept, utcDay } from '../src/lib/traffic.ts'
import type { Traffic } from '../src/lib/types.ts'

const HOUR = 3600_000
const point = (at: number, up = 0, down = 0, direct = 0) => ({ at: new Date(at).toISOString(), up, down, streams: 0, directUp: direct, directDown: 0 })
const T0 = Date.parse('2026-12-25T13:00:00Z')
const hours = (n: number): Traffic['series'] => Array.from({ length: n }, (_, i) => point(T0 + i * HOUR))
const days = (n: number): Traffic['series'] => Array.from({ length: n }, (_, i) => point(Date.parse('2026-11-27T00:00:00Z') + i * 24 * HOUR))

test('what goes through the relay and what does not are never added up', () => {
  const m = { up: 1, down: 2, streams: 3, directUp: 10, directDown: 20 }
  assert.equal(relayed(m), 3)
  assert.equal(directly(m), 30)
})

test('a look becomes a question to the hub', () => {
  assert.equal(trafficPath('/t', { span: 'hour' }), '/t?span=hour')
  assert.equal(trafficPath('/t', { span: 'day', device: 'd-1' }), '/t?span=day&device=d-1')
  assert.equal(trafficPath('/t', { span: 'hour', user: '7', service: 's&1', all: true }), '/t?span=hour&user=7&service=s%261&limit=100')
  assert.equal(trafficPath('/t', { span: 'hour', day: '2026-12-31' }), '/t?span=hour&from=2026-12-31T00%3A00%3A00Z&to=2027-01-01T00%3A00%3A00Z')
})

test('days are those of UTC, whatever the clock here says', () => {
  assert.equal(utcDay('2026-12-25T23:59:59Z'), '2026-12-25')
  assert.equal(dayAfter('2026-12-31'), '2027-01-01')
  assert.equal(dayAfter('2027-01-01', -1), '2026-12-31')
  assert.equal(stretchName('2026-12-25T00:00:00Z', 'day'), '2026-12-25')
})

test('an hour is named by the clock of whoever looks', () => {
  const name = stretchName('2026-12-25T13:00:00Z', 'hour')
  const h = new Date('2026-12-25T13:00:00Z').getHours()
  assert.match(name, /^\d\d-\d\d \d\d:\d\d–\d\d:\d\d$/)
  assert.ok(name.includes(` ${String(h).padStart(2, '0')}:`))
})

test('before anything was written down a zero says nothing', () => {
  const t = { series: hours(5), span: 'hour' as const }
  const from = (ms: number) => unkept({ ...t, since: new Date(ms).toISOString() })
  assert.equal(from(T0 - 90 * 24 * HOUR), 0)
  assert.equal(from(T0), 0)
  assert.equal(from(T0 + HOUR), 1, 'a stretch that ends when the records begin has none')
  assert.equal(from(T0 + 2 * HOUR - 1), 1, 'one of which a moment was recorded counts')
  assert.equal(from(T0 + 9 * HOUR), 5)
  assert.equal(unkept({ series: days(3), span: 'day', since: '2026-11-28T15:20:00Z' }), 1)
})

test('the stretch in which the records begin is only partly known', () => {
  const t = { span: 'hour' as const, since: new Date(T0 + HOUR / 2).toISOString() }
  assert.deepEqual(hours(3).map((p) => partly(p.at, t)), [true, false, false])
  assert.equal(partly(new Date(T0).toISOString(), { ...t, since: new Date(T0).toISOString() }), false, 'known from its first moment')
  assert.equal(partly(new Date(T0).toISOString(), { ...t, since: new Date(T0 + HOUR).toISOString() }), false, 'not known at all')
})

test('the stretch that is going on is not over', () => {
  assert.equal(unfinished('2026-12-25T13:00:00Z', 'hour', T0 + HOUR / 2), true)
  assert.equal(unfinished('2026-12-25T13:00:00Z', 'hour', T0 + HOUR), false)
  assert.equal(unfinished('2026-12-25T00:00:00Z', 'day', T0), true)
})

test('the busiest stretch', () => {
  assert.equal(busiest(hours(3), relayed), -1)
  const series = [point(1, 5), point(2, 3, 9), point(3, 12), point(4, 0, 0, 99)]
  assert.equal(busiest(series, relayed), 1, 'the first of two that are equal')
  assert.equal(busiest(series, directly), 3)
})

test('an axis has a few round numbers of one unit and holds the largest value', () => {
  const labels = (max: number) => scale(max).ticks.map((t) => t.label)
  assert.deepEqual(labels(1.5 * 1024 ** 3), ['0', '0.5 GiB', '1 GiB', '1.5 GiB'])
  assert.deepEqual(labels(1000 * 1024 ** 2), ['0', '500 MiB', '1000 MiB'])
  assert.deepEqual(labels(3), ['0', '1 B', '2 B', '3 B'])
  assert.deepEqual(labels(0), ['0'])
  for (const max of [1, 7, 1023, 1024, 1.1 * 1024 ** 2, 987654321, 5e13, 1e18]) {
    const { top, ticks } = scale(max)
    assert.ok(top >= max * (1 - 1e-9), `${max} fits`)
    assert.ok(ticks.length >= 2 && ticks.length <= 6, `${max}: ${ticks.length}`)
    assert.equal(ticks.at(-1)?.at, top)
    assert.ok(ticks.every((t) => t.label.length <= 9), ticks.map((t) => t.label).join())
  }
})

test('names under the columns keep their distance', () => {
  for (const [series, span] of [[hours(24), 'hour'], [days(30), 'day']] as const)
    for (const width of [240, 700, 1000]) {
      const list = marks(series, span, width)
      assert.ok(list.length >= 2, `${span} ${width}`)
      for (let k = 1; k < list.length; k++) assert.ok(((list[k]!.i - list[k - 1]!.i) * width) / series.length >= 50, `${span} ${width}`)
    }
  assert.equal(marks(days(30), 'day', 240).at(-1)?.label, '12-26', 'the latest day has its name')
  assert.ok(marks(hours(24), 'hour', 1000).some((m) => /^\d\d-\d\d$/.test(m.label)), 'midnight goes by its date')
})
