// Where the operator console reads, and what it gets from there.
import type { Device, Held, Limits, Order, Origins } from '@/lib/types'

export const OVERVIEW = '/api/v1/admin/overview'
export const USERS = '/api/v1/admin/users'
export const ORDERS = '/api/v1/admin/orders?limit='
export const ALL = '/api/v1/admin/devices'
/** The devices of one account. */
export const devicesOf = (user: string): string => `${ALL}?account=${encodeURIComponent(user)}`
export const AUDIT = '/api/v1/admin/audit?limit='
export const TRAFFIC = '/api/v1/admin/traffic'
export const LOOKUP = '/api/v1/admin/lookup'

/** What happened to a device, and around an account. How many follows. */
export const eventsOf = (device: string): string => `${ALL}/${encodeURIComponent(device)}/events?limit=`
export const timelineOf = (user: string): string => `${USERS}/${user}/timeline?limit=`
/** Everything the hub keeps about an account, as a file. */
export const exportOf = (user: string): string => `${USERS}/${user}/export`

/** Any device of the hub. */
export type Owned = Device & { owner: { id: number; login: string } }

/** Traffic an account holds beyond its month. The source is the order that paid for it, or admin. */
export interface Pack {
  id: string
  bytes: number
  used: number
  expires: string
  source: string
}

/** Annual extra device slots an account holds beyond its base/plan limit. */
export interface DevicePack {
  id: string
  count: number
  expires: string
  source: string
}

export interface User extends Partial<Origins> {
  id: number
  login: string
  name: string
  disabled: boolean
  devices: number
  services: number
  keys: number
  bytes: number
  /** What is left in its packs. */
  spare: number
  packs: Pack[]
  /** Active annual extra device slots stacked onto limits.devices. */
  extraDevices?: number
  devicePacks?: DevicePack[]
  /** What it may hold and use, all told. */
  limits: Limits
  /** What was set for this account alone. */
  own?: Partial<Limits>
  plan: Held | null
  /** The id of a plan that is written on the account and gives nothing: it ran out, or hub.yaml has it no more. */
  lapsed?: string
  note: string
  created: string
  seen: string
}

export interface Users {
  users: User[]
  period: string
  base: Limits
  plans: { id: string; name: string }[]
}

export interface Sale extends Order {
  user: number
  /** The payment gateway's own number, empty until something was paid. */
  trade: string
}

/** One line of the audit log. */
export interface Audited {
  action: string
  user: number
  subject: string
  /** What the subject was called then. Empty in older records, and where the subject is a name itself. */
  name: string
  origin: string
  at: string
}

export const toUser = (u: User): string => USERS + '/' + encodeURIComponent(u.id)
