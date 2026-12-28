// Plans, traffic packs and orders: what their numbers mean to a person, and
// the arithmetic on money and sizes, which is done in whole fen and bytes.
import { size } from './format.ts'
import { DEFAULT_LOCALE, type Locale } from './locale.ts'
import type { Tone } from './meaning.ts'
import type { Billing, Limits, Order } from './types.ts'

export type Limit = keyof Limits
export const LIMITS: readonly Limit[] = ['devices', 'services', 'keys', 'streams', 'quota', 'rate']

const NAME: Record<Limit, string> = {
  devices: '设备',
  services: '每台设备的服务',
  keys: 'API 密钥',
  streams: '每个服务的同时连接',
  quota: '每月流量',
  rate: '每条连接的速度',
}

const NAME_EN: Record<Limit, string> = {
  devices: 'Devices',
  services: 'Services per device',
  keys: 'API keys',
  streams: 'Connections per service at once',
  quota: 'Traffic per month',
  rate: 'Speed per connection',
}

export const limitName = (k: Limit, locale: Locale = DEFAULT_LOCALE): string => (locale === 'en' ? NAME_EN : NAME)[k]

const UNIT: Partial<Record<Limit, string>> = { devices: ' 台', services: ' 个', keys: ' 把', streams: ' 条' }

/** A limit in words. The two that are sizes say when there is none. */
export function limitValue(k: Limit, v: number, locale: Locale = DEFAULT_LOCALE): string {
  const en = locale === 'en'
  if (k === 'quota') return v ? size(v) : en ? 'Unlimited' : '不限'
  if (k === 'rate') return v ? size(v) + (en ? '/s' : '/秒') : en ? 'No separate limit' : '不单独限速'
  return v + (en ? '' : (UNIT[k] ?? ''))
}

/** The limits in which two sets are not the same. */
export const differing = (a: Limits, b: Limits): Limit[] => LIMITS.filter((k) => a[k] !== b[k])

/**
 * The limits an administrator set for this account alone, as far as they can
 * be told: what it has (excluding stacked annual device packs) is not what its
 * plan, or everybody's share, gives. Such a limit stands above any plan, so
 * buying one does not change it.
 */
export function alone(b: Pick<Billing, 'limits' | 'base' | 'plan' | 'plans' | 'extraDevices'>): Limit[] {
  const held = b.plan && b.plans.find((p) => p.id === b.plan?.id)
  const extra = b.extraDevices ?? 0
  const adjusted: Limits = extra ? { ...b.limits, devices: Math.max(0, b.limits.devices - extra) } : b.limits
  return differing(adjusted, held ? held.limits : b.base)
}

// --- Money -------------------------------------------------------------------------

const inFen = (yuan: string): number | null => {
  const m = /^(\d{1,9})(?:\.(\d{1,2}))?$/.exec(yuan)
  return m ? Number(m[1]) * 100 + Number((m[2] ?? '').padEnd(2, '0')) : null
}

/** A price as many times over, as the hub writes amounts. One that cannot be read stays as it is. */
export function times(yuan: string, n: number): string {
  const fen = inFen(yuan)
  if (fen === null) return yuan
  const sum = fen * n
  return `${Math.floor(sum / 100)}.${String(sum % 100).padStart(2, '0')}`
}

export const money = (yuan: string, locale: Locale = DEFAULT_LOCALE): string => (locale === 'en' ? '¥' + yuan : yuan + ' 元')

const CHANNEL: Record<string, [zh: string, en: string]> = {
  alipay: ['支付宝', 'Alipay'],
  wxpay: ['微信支付', 'WeChat Pay'],
  qqpay: ['QQ 钱包', 'QQ Wallet'],
}

/** A way of paying by the name people know it by. One this page does not know is shown as it is. */
export const channelOf = (channel: string, locale: Locale = DEFAULT_LOCALE): string =>
  Object.hasOwn(CHANNEL, channel) ? CHANNEL[channel]![locale === 'en' ? 1 : 0] : channel

// --- Orders ------------------------------------------------------------------------

export function orderState(status: string, locale: Locale = DEFAULT_LOCALE): { tone: Tone; label: string } {
  const en = locale === 'en'
  if (status === 'paid') return { tone: 'ok', label: en ? 'Paid' : '已付款' }
  if (status === 'pending') return { tone: 'warn', label: en ? 'Not paid yet' : '待付款' }
  if (status === 'cancelled') return { tone: 'off', label: en ? 'Cancelled' : '已取消' }
  return { tone: 'off', label: status }
}

/** What was bought. Translates Chinese duration suffixes on plan and annual device orders in EN locale. */
export function orderTitle(o: Pick<Order, 'kind' | 'title' | 'months' | 'years'>, locale: Locale = DEFAULT_LOCALE): string {
  if (locale !== 'en') return o.title
  if (o.kind === 'plan') {
    const tail = ` ${o.months} 个月`
    if (o.title.endsWith(tail)) return `${o.title.slice(0, -tail.length)}, ${o.months} ${o.months === 1 ? 'month' : 'months'}`
  }
  if (o.kind === 'devices') {
    const yrs = o.years ?? o.months
    const tail = ` ${yrs} 年`
    if (o.title.endsWith(tail)) return `${o.title.slice(0, -tail.length)}, ${yrs} ${yrs === 1 ? 'year' : 'years'}`
  }
  return o.title
}

// --- Sizes as people type them -------------------------------------------------------

export const MIB = 1024 ** 2
export const GIB = 1024 ** 3

/** What was typed, in whole bytes, or null when it is not a number. */
export function bytesOf(typed: string, unit: number): number | null {
  const text = typed.trim()
  // e-7 and the like is how inUnit writes less than a millionth.
  if (!/^\d+(?:\.\d+)?(?:e-\d+)?$/.test(text)) return null
  const bytes = Math.round(Number(text) * unit)
  return Number.isSafeInteger(bytes) ? bytes : null
}

/** Bytes as a number to edit. Read back with bytesOf it is the same size, to the byte. */
export const inUnit = (bytes: number, unit: number): string => String(bytes / unit)

// --- What an administrator sets ------------------------------------------------------

/** What the hub accepts. The two sizes may also be 0, for no limit. */
export const BOUNDS: Record<Limit, [least: number, most: number]> = {
  devices: [1, 1000],
  services: [1, 64],
  keys: [1, 100],
  streams: [1, 4096],
  quota: [1, Number.MAX_SAFE_INTEGER],
  rate: [4096, Number.MAX_SAFE_INTEGER],
}

/** The unit a size is typed in; the others are counted. */
export const TYPED: Partial<Record<Limit, number>> = { quota: GIB, rate: MIB }

/**
 * The limits of one account as they were typed: nothing where a field was
 * left empty, 0 where no limit was asked for. Or the first field that does
 * not hold a limit.
 */
export function readLimits(
  typed: (k: Limit) => string,
  free: (k: Limit) => boolean,
): { limits: Partial<Limits>; wrong?: undefined } | { wrong: Limit } {
  const limits: Partial<Limits> = {}
  for (const k of LIMITS) {
    const unit = TYPED[k]
    if (unit && free(k)) {
      limits[k] = 0
      continue
    }
    const text = typed(k).trim()
    if (!text) continue
    const v = unit ? bytesOf(text, unit) : /^\d+$/.test(text) ? Number(text) : null
    if (v === null || v < BOUNDS[k][0] || v > BOUNDS[k][1]) return { wrong: k }
    limits[k] = v
  }
  return { limits }
}

/** Whether two accounts' own limits come to the same. */
export const sameLimits = (a: Partial<Limits>, b: Partial<Limits>): boolean => LIMITS.every((k) => a[k] === b[k])

/** The last second of a day, by this computer's calendar: what ends on a day still holds on it. */
export function endOf(date: string): string | null {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(date)
  if (!m) return null
  const t = new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3]), 23, 59, 59)
  return Number.isNaN(t.getTime()) ? null : t.toISOString()
}
