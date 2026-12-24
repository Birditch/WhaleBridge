import assert from 'node:assert/strict'
import { afterEach, test } from 'node:test'
import { call, HubError, now } from '../src/lib/api.ts'

const real = globalThis.fetch
afterEach(() => {
  globalThis.fetch = real
})
let sent: RequestInit | undefined
const answers = (status: number, body: unknown, date = new Date()) => {
  globalThis.fetch = async (_, init) => {
    sent = init
    return new Response(status === 204 ? null : JSON.stringify(body), { status, headers: { date: date.toUTCString() } })
  }
}
const fails = (name: string) => {
  globalThis.fetch = async () => {
    throw new DOMException('no', name)
  }
}

test('a change carries the header another site cannot send, and a read does not', async () => {
  answers(200, { ok: true })
  await call('GET', '/x')
  assert.deepEqual(sent?.headers, {})
  await call('PATCH', '/x', { a: 1 })
  assert.deepEqual(sent?.headers, { 'X-Whale-Hub': '1', 'Content-Type': 'application/json' })
  assert.equal(sent?.body, '{"a":1}')
})

test('a refusal comes with the words of the hub', async () => {
  answers(409, { error: { code: 'conflict', message: '重名' } })
  await assert.rejects(call('PATCH', '/x', {}), (e: HubError) => e.status === 409 && e.code === 'conflict' && e.message === '重名')
  answers(502, 'x')
  await assert.rejects(call('GET', '/x'), { message: '门户返回错误（HTTP 502）。' })
  answers(204, null)
  assert.equal(await call('POST', '/x', {}), null)
})

test('a change without an answer is not said to have failed', async () => {
  fails('TimeoutError')
  await assert.rejects(call('DELETE', '/x'), { status: 0, message: '门户在 12 秒内没有回答，不能确定操作是否完成。请先看最新状态，再决定是否重试。' })
  await assert.rejects(call('GET', '/x', undefined, 40000), { message: '门户在 40 秒内没有回答。' })
  fails('TypeError')
  await assert.rejects(call('GET', '/x'), { message: '连不上门户，请检查网络。' })
})

test('the clock follows the server once they differ by more than two seconds', async () => {
  answers(200, {}, new Date(Date.now() + 3600_000))
  await call('GET', '/x')
  assert.ok(Math.abs(now() - Date.now() - 3600_000) < 2000)
  answers(200, {})
  await call('GET', '/x')
  assert.ok(Math.abs(now() - Date.now()) < 50)
})
