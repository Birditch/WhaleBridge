import assert from 'node:assert/strict'
import { test } from 'node:test'
import { ago, day, elapsed, ms, num, size, span, stamp, time } from '../src/lib/format.ts'

const at = (iso: string) => Date.parse(iso)
const NOW = at('2026-12-24T12:00:00Z')

test('stamp takes a time and nothing else', () => {
  assert.equal(stamp('2026-12-24T12:00:00Z'), NOW)
  for (const v of [null, undefined, '', 'soon', '0001-01-01T00:00:00Z']) assert.equal(stamp(v), 0)
})

test('size keeps one decimal below a hundred, and none for bytes', () => {
  assert.equal(size(0), '0 B')
  assert.equal(size(1023), '1023 B')
  assert.equal(size(1024), '1.0 KiB')
  assert.equal(size(2_400_000), '2.3 MiB')
  assert.equal(size(150 * 1024), '150 KiB')
  assert.equal(size(3 * 1024 ** 4), '3.0 TiB')
  assert.equal(size(5000 * 1024 ** 5), '5000 PiB')
  assert.equal(size(Number.NaN), '0 B')
})

test('span uses the largest unit that fits', () => {
  assert.equal(span(59), '不到 1 分钟')
  assert.equal(span(60), '1 分钟')
  assert.equal(span(3599), '59 分钟')
  assert.equal(span(7200), '2 小时')
  assert.equal(span(86400 * 40), '40 天')
})

test('ago counts from the time it is given', () => {
  assert.equal(ago('2026-12-24T11:59:30Z', NOW), '刚刚')
  assert.equal(ago('2026-12-24T09:00:00Z', NOW), '3 小时前')
  assert.equal(ago('2026-12-24T12:00:05Z', NOW), '刚刚', 'a clock a little ahead')
  assert.equal(elapsed('2026-12-24T12:00:05Z', NOW), 0)
})

test('ms, num, day and time', () => {
  assert.equal(ms(0.05), '小于 0.1 ms')
  assert.equal(ms(0.297), '0.3 ms')
  assert.equal(ms(12), '12 ms')
  assert.equal(ms(321.6), '322 ms')
  assert.equal(num(1234567), '1,234,567')
  const local = new Date(2026, 0, 5, 7, 3).getTime()
  assert.equal(day(local), '2026-01-05')
  assert.equal(time(local), '2026-01-05 07:03')
})
