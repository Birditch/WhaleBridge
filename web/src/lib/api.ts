// Talking to the hub this page came from.
import { stamp } from './format.ts'

export class HubError extends Error {
  /** The HTTP status, or 0 when there was no answer. */
  readonly status: number
  readonly code: string
  constructor(message: string, status = 0, code = '') {
    super(message)
    this.name = 'HubError'
    this.status = status
    this.code = code
  }
}

export const messageOf = (e: unknown): string => (e instanceof Error ? e.message : String(e))

let skew = 0 // the server's clock minus this one, from the Date header

/** The time by the server's clock. */
export const now = (): number => Date.now() + skew

/** A local time put on the server's clock. */
export const onServer = (local: number): number => local + skew

const silence = (e: unknown, read: boolean, wait: number): string =>
  e instanceof Error && e.name === 'TimeoutError'
    ? `门户在 ${wait / 1000} 秒内没有回答${read ? '。' : '，不能确定操作是否完成。请先看最新状态，再决定是否重试。'}`
    : '连不上门户，请检查网络。'

/**
 * One request. Only requests that change something carry X-Whale-Hub, the
 * header another site cannot send. A refusal is thrown with the hub's own words.
 */
export async function call<T>(method: string, path: string, body?: unknown, wait = 12000): Promise<T> {
  const read = method === 'GET'
  let r: Response
  try {
    r = await fetch(path, {
      method,
      cache: 'no-store',
      headers: read ? {} : { 'X-Whale-Hub': '1', 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
      signal: AbortSignal.timeout(wait),
    })
  } catch (e) {
    throw new HubError(silence(e, read, wait))
  }
  const date = stamp(r.headers.get('date'))
  if (date) skew = Math.abs(date - Date.now()) > 2000 ? date - Date.now() : 0
  if (r.status === 204) return null as T
  const j = (await r.json().catch(() => null)) as { error?: { code?: string; message?: string } } | null
  if (!r.ok)
    throw new HubError(j?.error?.message || `门户返回错误（HTTP ${r.status}）。`, r.status, j?.error?.code)
  if (!j) throw new HubError('门户返回的内容无法识别。', r.status)
  return j as T
}
