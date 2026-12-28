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

/** What a computer said of itself. An empty text or a zero says that it could not tell. */
export interface Facts {
  /** darwin, linux or windows. */
  system: string
  release: string
  kernel: string
  arch: string
  cpus: number
  memoryGiB: number
  version: string
  /** What put whale there: homebrew, scoop, deb, rpm, msi, script or file. */
  package: string
  /** Whose service it is: user or system. */
  scope: string
  /** What keeps it running: launchd, systemd, windows or none. */
  manager: string
  /** container, wsl, vm or none. */
  virtual: string
  zone: string
  offset: string
  locale: string
  /** on or off, as update is. */
  direct: string
  update: string
}

/** When something came, and from which address. Whoever asks with an API key is not told the address. */
export interface Sighting {
  at: string
  origin?: string
}

/** What the hub knows of the computer behind a device. All of it is null for one that has not said or done it yet. */
export interface Known {
  /** How the computer is now, and how it was when it signed in for the first time. */
  facts: (Facts & { at: string }) | null
  first: (Facts & { at: string }) | null
  /** When it took the place it has. */
  enrolled: Sighting | null
  /** Its latest status call. */
  called: Sighting | null
  /** The last time it connected to the relay. */
  linked: Sighting | null
}

export interface Device extends Known {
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

/** One time somebody signed in on the web. agent is the browser, as it calls itself. */
export interface Entrance extends Sighting {
  origin: string
  agent: string
}

/** How an account signed in on the web, and what GitHub says of it to everybody. Null until it signs in again after the hub began to keep this. */
export interface Origins {
  logins: { first: Entrance; latest: Entrance; count: number } | null
  github: { created: string | null; email: string | null; profile: string | null } | null
}

export interface Me extends Origins {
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
  /** spare is what is left in the account's traffic packs; extraDevices is active annual device slots. */
  usage: { devices: number; services: number; keys: number; bytes: number; period: string; spare: number; extraDevices?: number }
}

/** A plan on offer. The price is in yuan for one month, the limits are what an account has while it holds the plan. */
export interface Plan {
  id: string
  name: string
  note: string
  price: string
  limits: Limits
}

/** Extra device slots on offer, billed by the year. */
export interface DeviceOffer {
  id: string
  name: string
  note: string
  price: string
  count: number
  days: number
}

/** A traffic pack on offer (typically 365-day annual validity). */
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
  quantity?: number
  /** Extra device slots and years when kind === 'devices'. */
  devices?: number
  years?: number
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
  deviceOffers?: DeviceOffer[]
  offers: Offer[]
  plan: Held | null
  limits: Limits
  /** What every account has without a plan. */
  base: Limits
  /** Active annual extra device slots stacked onto limits.devices. */
  extraDevices?: number
  packs: { bytes: number; used: number; expires: string }[]
  devicePacks?: { count: number; expires: string }[]
  orders: Order[]
  mostMonths: number
  mostYears?: number
  mostQuantity?: number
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

/** What moved in some time: through the relay, and on direct connections, which only the device can count. up is towards the service. */
export interface Moved {
  up: number
  down: number
  streams: number
  directUp: number
  directDown: number
}

export interface Named {
  id: string
  name: string
  removed: boolean
}

/** Whose it is. Only an administrator is told; null is a route of the relay's own configuration. */
export interface Owned {
  owner?: { id: number; login: string } | null
}

export interface Traffic {
  span: 'hour' | 'day'
  from: string
  to: string
  /** The moment this hub began to write traffic down, or since when it still has it: a zero before that says nothing. */
  since: string
  totals: Moved
  series: (Moved & { at: string })[]
  devices: (Named & Owned & Moved)[]
  services: (Named & Owned & Moved & { device: Named | null })[]
  /** Only of the whole hub. */
  accounts?: ({ id: number; login: string; name: string } & Moved)[]
}

/** Something that happened to a device, or to a whole account when it names none. */
export interface Happening {
  at: string
  kind: string
  /** What happened, exactly, and the values it names. Neither changes; the sentence in detail may. */
  code: string
  args: Record<string, unknown>
  detail: string
  /** Not told to whoever asks with an API key; args and detail of an address event are empty for them as well. */
  origin?: string
  device: { id: string; name: string } | null
  /** Whose it is, also of a device that is gone. Only an administrator is told. */
  owner?: { id: number; login: string }
}
