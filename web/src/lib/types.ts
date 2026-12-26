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

export interface Me {
  id: number
  login: string
  name: string
  avatar: string
  admin: boolean
  hub: string
  relay: string
  tunnel: string
  limits: { devices: number; services: number; keys: number; streams: number; quota: number; rate: number }
  usage: { devices: number; services: number; keys: number; bytes: number; period: string }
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
  version: string
  since: string
  signup: string
  login: boolean
  signedIn: boolean
  devices: number
  devicesOnline: number
  services: number
  servicesReady: number
  streamsActive: number
  streamsTotal: number
  bytesTotal: number
  region: string | null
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
