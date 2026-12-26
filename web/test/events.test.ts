import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { browserOf } from '../src/lib/agent.ts'
import { eventOf } from '../src/lib/events.ts'

const ARGS: Record<string, Record<string, unknown>> = {
  version: { from: '0.5.0', to: '0.6.0' },
  address: { from: '203.0.113.7', to: '2001:db8::9' },
  renewed: { until: '2027-03-20T12:00:00Z' },
  quota_used: { period: '2026-12' },
  quota_restored: { period: '2026-12' },
  dropped: { count: 12 },
}

/** The codes as the manual lists them: a row names its kind, or stands under the one before it. */
function listed(): [kind: string, code: string][] {
  const manual = readFileSync(new URL('../../docs/operations.md', import.meta.url), 'utf8')
  const table = manual.slice(manual.indexOf('| `kind` | `code` |')).split('\n\n')[0]!
  let kind = ''
  return table
    .split('\n')
    .slice(2)
    .flatMap((row) => {
      const [, k = '', codes = ''] = row.split('|')
      kind = /`(\w+)`/.exec(k)?.[1] ?? kind
      return [...codes.matchAll(/`([\w.]+)`/g)].map((m): [string, string] => [kind, m[1]!])
    })
}

test('every event in the manual has words of its own in both languages', () => {
  const codes = listed()
  assert.ok(codes.length >= 24, `the table in the manual was not found: ${codes.length}`)
  for (const [kind, code] of codes) {
    // The sentence of the hub is one that must not show through.
    const e = { kind, code, args: ARGS[code] ?? {}, detail: '门户自己的句子' }
    for (const locale of ['zh', 'en'] as const) {
      const told = eventOf(e, locale)
      assert.notEqual(told.label, kind, `${code} ${locale}`)
      assert.notEqual(told.text, e.detail, `${code} ${locale}`)
      assert.equal(told.text === '', code === 'online', `${code} ${locale}`)
      assert.ok(!/[{}]|undefined/.test(told.text), `${code}: ${told.text}`)
      if (locale === 'en') assert.ok(!/[\u4e00-\u9fff]/.test(told.label + told.text), `${code}: ${told.text}`)
      assert.equal(told.raw, kind === 'offline' ? e.detail : undefined, code)
    }
  }
})

test('versions, addresses, days, months and counts come through', () => {
  const text = (code: string) => eventOf({ kind: code, code, args: ARGS[code]!, detail: '' }, 'en').text
  assert.equal(text('version'), '0.5.0 → 0.6.0')
  assert.equal(text('address'), '203.0.113.7 → 2001:db8::9')
  assert.match(text('renewed'), /\b2027-03-2[01]\b/)
  assert.match(text('quota_used'), /\b2026-12\b/)
  assert.match(text('dropped'), /\b12\b/)
})

test('an event whose addresses are kept back says that it happened, and nothing of undefined ones', () => {
  for (const locale of ['zh', 'en'] as const) {
    const told = eventOf({ kind: 'address', code: 'address', args: {}, detail: '' }, locale)
    assert.equal(told.label, { zh: '换了来源 IP', en: 'New source IP' }[locale])
    assert.equal(told.text, '')
    assert.ok(!('raw' in told))
  }
})

test('what a newer hub may say is shown in its own words', () => {
  assert.deepEqual(eventOf({ kind: 'moved', code: 'moved', args: {}, detail: '搬家了' }, 'en'), { tone: 'off', label: 'moved', text: '搬家了' })
  assert.deepEqual(eventOf({ kind: 'offline', code: 'offline.unheard', args: {}, detail: '没听说过' }), { tone: 'off', label: '离线', text: '没听说过' })
  assert.equal(eventOf({ kind: 'version', code: 'version', args: {}, detail: '0.5.0 → 0.6.0' }).text, '0.5.0 → 0.6.0', 'a value that did not come')
  assert.equal(eventOf({ kind: 'toString', code: 'constructor', args: {}, detail: '' }).label, 'toString')
})

test('a browser is called by its own name, not by those it names as well', () => {
  const mac = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/'
  for (const [agent, is] of [
    [mac + '537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36', 'Chrome 143 · macOS'],
    [mac + '605.1.15 (KHTML, like Gecko) Version/27.1 Safari/605.1.15', 'Safari 27 · macOS'],
    ['Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36 Edg/143.0.0.0', 'Edge 143 · Windows'],
    ['Mozilla/5.0 (X11; Linux x86_64; rv:146.0) Gecko/20100101 Firefox/146.0', 'Firefox 146 · Linux'],
    ['Mozilla/5.0 (iPhone; CPU iPhone OS 18_7 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/27.0 Mobile/15E148 Safari/604.1', 'Safari 27 · iPhone'],
    ['Mozilla/5.0 (Linux; Android 10; K) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Mobile Safari/537.36', 'Chrome 143 · Android'],
    ['curl/8.7.1', ''],
    ['', ''],
  ] as const)
    assert.equal(browserOf(agent), is, agent)
})
