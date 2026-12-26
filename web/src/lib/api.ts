// Talking to the hub this page came from.
import { stamp } from './format.ts'
import { DEFAULT_LOCALE, normalizeLocale, type Locale } from './locale.ts'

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

const activeLocale = (): Locale =>
  typeof document !== 'undefined' ? normalizeLocale(document.documentElement?.dataset.lang) ?? DEFAULT_LOCALE : DEFAULT_LOCALE

const silence = (e: unknown, read: boolean, wait: number, locale: Locale): string => {
  if (e instanceof Error && e.name === 'TimeoutError') {
    const secs = wait / 1000
    if (locale === 'en') {
      return read
        ? `The hub did not respond within ${secs}s.`
        : `The hub did not respond within ${secs}s, so the outcome is uncertain. Check the latest status before retrying.`
    }
    return `门户在 ${secs} 秒内没有回答${read ? '。' : '，不能确定操作是否完成。请先看最新状态，再决定是否重试。'}`
  }
  return locale === 'en' ? 'Cannot reach the hub. Check your network connection.' : '连不上门户，请检查网络。'
}

const EN_ERROR_BY_CODE: Record<string, string> = {
  unauthenticated: 'You are not signed in, or your session has expired.',
  forbidden: 'You do not have permission to perform this action.',
  csrf: 'Request was blocked by cross-site protection. Refresh and try again.',
  account_disabled: 'This account is currently disabled.',
  not_found: 'The requested item was not found.',
  conflict: 'This action conflicts with the current state.',
  closed: 'Nothing can be bought on this hub. Ask whoever runs it.',
  quota: 'Account or server quota limit reached.',
  invalid: 'Invalid input. Check the submitted fields.',
  unsupported: 'This option is not supported for this service or hub.',
  rate_limited: 'Too many requests. Please wait a moment and try again.',
  unavailable: 'The hub is temporarily unavailable. Please try again shortly.',
  busy: 'The hub is busy right now. Please try again shortly.',
  changed: 'Account state changed while reviewing. Please verify again.',
  confirm: 'Please confirm this action before proceeding.',
  upgrade_required: 'Your whale client is outdated. Please upgrade and try again.',
}

function localizedError(code: string | undefined, serverMessage: string | undefined, status: number, locale: Locale): string {
  if (locale === 'en') {
    if (code && Object.hasOwn(EN_ERROR_BY_CODE, code)) return EN_ERROR_BY_CODE[code]!
    if (serverMessage && !/[\u4e00-\u9fff]/.test(serverMessage)) return serverMessage
    return `Hub returned an error (HTTP ${status}).`
  }
  return serverMessage || `门户返回错误（HTTP ${status}）。`
}

/**
 * One request. Only requests that change something carry X-Whale-Hub, the
 * header another site cannot send. Refusals are localized by code in English.
 */
export async function call<T>(method: string, path: string, body?: unknown, wait = 12000): Promise<T> {
  const read = method === 'GET'
  const locale = activeLocale()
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
    throw new HubError(silence(e, read, wait, locale))
  }
  const date = stamp(r.headers.get('date'))
  if (date) skew = Math.abs(date - Date.now()) > 2000 ? date - Date.now() : 0
  if (r.status === 204) return null as T
  const j = (await r.json().catch(() => null)) as { error?: { code?: string; message?: string } } | null
  if (!r.ok)
    throw new HubError(
      localizedError(j?.error?.code, j?.error?.message, r.status, locale),
      r.status,
      j?.error?.code,
    )
  if (!j) throw new HubError(locale === 'en' ? 'Unrecognized response from the hub.' : '门户返回的内容无法识别。', r.status)
  return j as T
}
