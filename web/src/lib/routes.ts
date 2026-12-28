// The addresses inside /app and /admin, which live after the #, and the way back from signing in.

/** Which traffic to look at. */
export interface Look {
  /** The last day by the hour, or the last month by the day. */
  span: 'hour' | 'day'
  /** One day by the hour, as UTC counts days. */
  day?: string
  /** The number of an account. */
  user?: string
  device?: string
  service?: string
  /** As many lines as the hub gives, instead of the first few. */
  all?: boolean
}

/** The pages of something that has several: the first is the one its plain address opens. */
export const DEVICE_TABS = ['overview', 'machine', 'events', 'settings'] as const
export type DeviceTab = (typeof DEVICE_TABS)[number]
/** An administrator changes nothing on a device, so there is no page of settings. */
export const SEEN_TABS = ['overview', 'machine', 'events'] as const
export type SeenTab = (typeof SEEN_TABS)[number]
export const USER_TABS = ['overview', 'devices', 'events', 'more'] as const
export type UserTab = (typeof USER_TABS)[number]

const tabOf = <T extends string>(all: readonly T[], named: string): T => all.find((t) => t === named) ?? (all[0] as T)

export type AccountRoute =
  | { view: 'list' }
  | { view: 'traffic'; look: Look }
  | { view: 'me' }
  | { view: 'device'; id: string; tab: DeviceTab }
  | { view: 'service'; id: string }
  | { view: 'keys' }
  | { view: 'billing'; order?: string }

const parts = (hash: string): [string, string, string] => {
  const [, a = '', b = '', c = ''] = hash.split('/')
  let id = b
  try {
    id = decodeURIComponent(b)
  } catch {
    // Not an encoding of anything: taken as it is, and found to name nothing.
  }
  return [a, id, c]
}

/** A day as it is written in an address: one there is, no 31st of February. */
const isDay = (v: string): boolean => /^\d{4}-\d\d-\d\d$/.test(v) && new Date(Date.parse(v) || 0).toISOString().startsWith(v)

function lookOf(query: string | undefined): Look {
  const q = new URLSearchParams(query)
  const look: Look = { span: q.get('span') === 'day' ? 'day' : 'hour' }
  const day = q.get('day') ?? ''
  if (isDay(day)) Object.assign(look, { span: 'hour', day })
  if (/^\d{1,19}$/.test(q.get('user') ?? '')) look.user = q.get('user')!
  for (const k of ['device', 'service'] as const) if (q.get(k)) look[k] = q.get(k)!
  if (q.get('all')) look.all = true
  return look
}

export function toTraffic(look: Partial<Look>): string {
  const q = new URLSearchParams()
  if (look.day) q.set('day', look.day)
  else if (look.span === 'day') q.set('span', 'day')
  for (const k of ['user', 'device', 'service'] as const) if (look[k]) q.set(k, look[k])
  if (look.all) q.set('all', '1')
  return '#/traffic' + (q.size ? '?' + q : '')
}

export function accountRoute(hash: string): AccountRoute {
  const [a, id, tab] = parts(hash)
  if (a === 'keys' || a === 'me') return { view: a }
  // Somebody coming back from paying brings the number of the order: #/billing?order=…
  const [page, query] = a.split('?')
  if (page === 'traffic') return { view: 'traffic', look: lookOf(query) }
  if (page === 'billing') {
    const order = new URLSearchParams(query).get('order')
    return order ? { view: 'billing', order } : { view: 'billing' }
  }
  if (a === 'd' && id) return { view: 'device', id, tab: tabOf(DEVICE_TABS, tab) }
  if (a === 's' && id) return { view: 'service', id }
  return { view: 'list' }
}

const LISTS = ['users', 'orders', 'devices', 'audit'] as const

export type OperatorRoute =
  | { view: 'overview' | (typeof LISTS)[number] }
  | { view: 'traffic'; look: Look }
  | { view: 'user'; id: string; tab: UserTab }
  | { view: 'device'; id: string; tab: SeenTab }

export function operatorRoute(hash: string): OperatorRoute {
  const [a, id, tab] = parts(hash)
  const [page, query] = a.split('?')
  if (page === 'traffic') return { view: 'traffic', look: lookOf(query) }
  if (a === 'u' && /^\d{1,19}$/.test(id)) return { view: 'user', id, tab: tabOf(USER_TABS, tab) }
  if (a === 'd' && id) return { view: 'device', id, tab: tabOf(SEEN_TABS, tab) }
  return { view: LISTS.find((v) => v === a) ?? 'overview' }
}

/** The first page of something needs no name. */
const page = (tab?: string): string => (tab && tab !== 'overview' ? '/' + tab : '')

export const toDevice = (id: string, tab?: DeviceTab): string => '#/d/' + encodeURIComponent(id) + page(tab)
/** The page of an account, which only an administrator has. */
export const toAccount = (id: number | string, tab?: UserTab): string => '#/u/' + id + page(tab)
export const toService = (id: string): string => '#/s/' + encodeURIComponent(id)

/** Signing in with GitHub, coming back to this path of the hub. */
export const signin = (path: string): string => '/auth/github?next=' + encodeURIComponent(path)
