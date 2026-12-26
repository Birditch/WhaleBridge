// What the hub's API returns, as far as the pages read it.
export type Mode = 'private' | 'login' | 'link' | 'public'

export interface Service {
  id: string
  name: string
  proto: string
  mode: string
  state: string
  paused: boolean
  address: string | null
  allow: string[]
  device: { id: string; name: string }
  created: string
  pool: { idle: number; active: number; waiting: number; unverified: number }
  traffic: { up: number; down: number; streams: number }
  /** Computers connected to the service without the relay in between. A hub before 0.5 does not say. */
  direct?: number
  probe: { state: string; at: string | null; ms: number; error: string }
  lastError: { code: string; text: string; at: string } | null
}

export interface Device {
  id: string
  name: string
  online: boolean
  vacant: boolean
  created: string
  expires: string | null
  since: string | null
  seen: string | null
  platform: string
  version: string
  rttMs: number | null
  services: Service[]
}

/** What an account may hold and use. Sizes are in bytes; quota 0 is no monthly limit, rate 0 none of its own. */
export interface Limits {
  /** Devices of the account. */
  devices: number
  /** Services of one device. */
  services: number
  keys: number
  /** Connections of one service at the same time. */
  streams: number
  /** Traffic of a calendar month. */
  quota: number
  /** What one connection may move in a second. */
  rate: number
}

/** The plan an account holds. Without an end it was given by an administrator, for good. */
export interface Held {
  id: string
  name: string
  until?: string
}

export interface Me {
  id: number
  login: string
  name: string
  avatar: string
  admin: boolean
  hub: string
  relay: string
  tunnel: string
  /** What this account may hold and use, its plan and what was set for it alone included. */
  limits: Limits
  plan: Held | null
  /** spare is what is left in the account's traffic packs. */
  usage: { devices: number; services: number; keys: number; bytes: number; period: string; spare: number }
}

/** A plan on offer. The price is in yuan for one month, the limits are what an account has while it holds the plan. */
export interface Plan {
  id: string
  name: string
  note: string
  price: string
  limits: Limits
}

/** A traffic pack on offer. */
export interface Offer {
  id: string
  name: string
  note: string
  price: string
  bytes: number
  days: number
}

export interface Order {
  id: string
  kind: string
  product: string
  title: string
  months: number
  /** What a pack holds and how long it lasts, as it was when it was ordered. */
  bytes?: number
  days?: number
  amount: string
  channel: string
  status: string
  created: string
  paid?: string
}

export interface Billing {
  /** Whether anything can be bought here. Without it, an administrator gives plans and packs out by hand. */
  open: boolean
  channels: string[]
  plans: Plan[]
  offers: Offer[]
  plan: Held | null
  limits: Limits
  /** What every account has without a plan. */
  base: Limits
  packs: { bytes: number; used: number; expires: string }[]
  orders: Order[]
  mostMonths: number
}

export interface Key {
  id: string
  name: string
  prefix: string
  scopes: string[]
  expires: string | null
  used: string | null
  usedCount: number
}

export interface Summary {
  signup: string
  login: boolean
  signedIn: boolean
  repo: string
  web: boolean
}

export interface Place {
  kind: 'new' | 'fill' | 'takeover'
  name: string
  online: boolean
  services: string[] | null
  /** Names this outcome. Sent back with an approval, which then holds for this outcome only. */
  seen?: string
}

/** A machine asking to be let in, as the approval page shows it. */
export interface Request {
  code: string
  name: string
  platform: string
  version: string
  from: string
  same_origin: boolean
  expires: string
  blocked?: string
  place?: Place
}
