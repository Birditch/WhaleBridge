import assert from 'node:assert/strict'
import { test } from 'node:test'
import { browserOf } from '../src/lib/agent.ts'
import { eventOf } from '../src/lib/events.ts'

// Everything the hub writes into an event, word for word: internal/hub and internal/tunnel.
const WRITTEN: [kind: string, detail: string][] = [
  ['enrolled', '新设备'],
  ['enrolled', '重新登录，回到原来的位置'],
  ['replaced', '新的登录接替了它，原来的密钥失效'],
  ['online', ''],
  ['online', '接替了还没断开的旧连接'],
  ['offline', '对端发来意外的控制字节'],
  ['offline', '对端不再应答'],
  ['offline', '心跳应答超时'],
  ['offline', '对端关闭了连接'],
  ['offline', '连接被重置'],
  ['offline', '连接已被本端关闭'],
  ['offline', '连接中断'],
  ['offline', '中继停止或重新加载'],
  ['version', '0.5.0 → 0.6.0'],
  ['renewed', '新的证书到 2027-03-20 为止'],
  ['address', '203.0.113.7 → 198.51.100.20'],
  ['revoked', '在控制台里'],
  ['revoked', '用 API 密钥'],
  ['revoked', '这台设备自己退出了登录'],
  ['removed', '由这台设备自己移除'],
  ['dropped', '变化太频繁，这一小时里另有 12 条没有逐条记下'],
  ['quota_used', '2026-12'],
  ['quota_restored', '2026-12'],
]

test('every event the hub writes has words in both languages', () => {
  for (const [kind, detail] of WRITTEN) {
    const zh = eventOf(kind, detail, 'zh')
    const en = eventOf(kind, detail, 'en')
    assert.notEqual(zh.label, kind, kind)
    assert.ok(!/[\u4e00-\u9fff]/.test(en.label + en.text), `${kind} ${detail}: ${en.text}`)
    assert.equal(zh.text === '', detail === '', detail)
    if (kind === 'offline') assert.equal(zh.raw, detail)
    else assert.equal(zh.raw, undefined)
  }
})

test('dates, numbers, versions and addresses come through', () => {
  assert.equal(eventOf('version', '0.5.0 → 0.6.0', 'en').text, '0.5.0 → 0.6.0')
  assert.match(eventOf('renewed', '新的证书到 2027-03-20 为止', 'en').text, /2027-03-20/)
  assert.match(eventOf('dropped', '变化太频繁，这一小时里另有 12 条没有逐条记下', 'en').text, /\b12\b/)
  assert.match(eventOf('quota_used', '2026-12').text, /2026-12/)
})

test('what a newer hub may say is shown as it came', () => {
  assert.deepEqual(eventOf('moved', '搬家了', 'en'), { tone: 'off', label: 'moved', text: '搬家了' })
  assert.deepEqual(eventOf('offline', 'constructor'), { tone: 'off', label: '离线', text: 'constructor' })
  assert.equal(eventOf('toString', '').label, 'toString')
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
