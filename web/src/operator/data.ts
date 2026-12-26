// Where the operator console reads, and what it gets from there.
import type { Held, Limits, Order } from '@/lib/types'

export const OVERVIEW = '/api/v1/admin/overview'
export const USERS = '/api/v1/admin/users'
export const ORDERS = '/api/v1/admin/orders?limit='
export const ALL = '/api/v1/admin/devices'
export const AUDIT = '/api/v1/admin/audit?limit='

/** The first look at a list that grows, and the most the hub gives of it. */
export const FEW = 100
export const MOST = 500

/** Traffic an account holds beyond its month. The source is the order that paid for it, or admin. */
export interface Pack {
  id: string
  bytes: number
  used: number
  expires: string
  source: string
}

export interface User {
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

export const toUser = (u: User): string => USERS + '/' + encodeURIComponent(u.id)
