// What wants a look among the devices of an account, and the order they are shown in.
import { DEFAULT_LOCALE, type Locale } from './locale.ts'
import { expiry, presence, verdict, type Tone } from './meaning.ts'
import { toAccount, toDevice, toService } from './routes.ts'
import type { Device } from './types.ts'

/** Something that wants a look: whose it is, what is the matter, and the page that says more. */
export interface Trouble {
  key: string
  /** The device it is on, by ID. */
  device: string
  tone: Tone
  href: string
  where: string
  what: string
}

const CERT: Record<Locale, [expired: string, soon: string]> = {
  zh: ['证书已过期', '证书快到期了'],
  en: ['Certificate expired', 'Certificate expires soon'],
}

/**
 * What wants a look, the worst first: a device nothing is signed in on, a certificate that ran out or is about to,
 * a service that cannot be reached although its device is there. A device that is merely switched off is no trouble,
 * and neither is a service somebody paused.
 */
export function troubles(devices: Device[], signin: string, now: number, locale: Locale = DEFAULT_LOCALE): Trouble[] {
  const found: Trouble[] = []
  for (const d of devices) {
    // What is the matter with a device nobody is signed in on is said once, not again for each of its services.
    if (d.vacant) {
      found.push({ key: d.id, device: d.id, tone: 'warn', href: toDevice(d.id), where: d.name, what: presence(d, now, locale).label })
      continue
    }
    const end = expiry(d, now, locale)
    if (end.tone === 'err' || end.tone === 'warn')
      found.push({
        key: d.id,
        device: d.id,
        tone: end.tone,
        href: toDevice(d.id),
        where: d.name,
        what: CERT[locale][end.tone === 'err' ? 0 : 1],
      })
    for (const s of d.services) {
      const v = verdict(s, signin, locale)
      if (v.tone === 'err' || v.tone === 'warn')
        found.push({ key: s.id, device: d.id, tone: v.tone, href: toService(s.id), where: d.name + ' / ' + s.name, what: v.label })
    }
  }
  return found.sort((a, b) => Number(b.tone === 'err') - Number(a.tone === 'err'))
}

/** The devices somebody is most likely to look for come first: those that are connected, then by name. */
export const byPresence = (a: Device, b: Device): number =>
  Number(b.online) - Number(a.online) || Number(a.vacant) - Number(b.vacant) || a.name.localeCompare(b.name)

/** An account as far as its month and its plan go. */
export interface Spending {
  id: number
  login: string
  disabled: boolean
  bytes: number
  /** What is left in its packs. */
  spare: number
  limits: { quota: number }
  /** A plan that is written on it and gives nothing any more. */
  lapsed?: string
}

/** Whether an account has used up its month and has no pack to go on with. */
export const spent = (u: Pick<Spending, 'bytes' | 'spare' | 'limits'>): boolean =>
  u.limits.quota > 0 && u.bytes >= u.limits.quota && !u.spare

/** How full the relay is: the channels devices hold open against how many it lets them, and who waits for one. */
export interface Load {
  slots: number
  limit: number
  waiting: number
}

/** Something on the hub that somebody running it may want to do something about. */
export interface Todo {
  key: string
  kind: 'slots' | 'waiting' | 'quota' | 'lapsed'
  tone: Tone
  /** The account it is about and its page; the relay itself has neither. */
  who?: string
  href?: string
  /** Per cent of the channels in use, or how many wait. */
  n?: number
}

/** From this share of the channels on, the relay is about to turn devices away. */
const NEARLY = 0.9

/**
 * What wants doing on a hub, the worst first: a relay that is full or has a queue, an account whose month is used up
 * with no pack to go on, an account whose plan gives nothing any more. An account that is disabled uses nothing and
 * is left out.
 */
export function todos(users: Spending[], load: Load): Todo[] {
  const found: Todo[] = []
  if (load.limit > 0 && load.slots >= load.limit * NEARLY)
    found.push({ key: 'slots', kind: 'slots', tone: load.slots >= load.limit ? 'err' : 'warn', n: Math.round((load.slots / load.limit) * 100) })
  if (load.waiting > 0) found.push({ key: 'waiting', kind: 'waiting', tone: 'warn', n: load.waiting })
  for (const u of users) {
    if (u.disabled) continue
    if (spent(u)) found.push({ key: 'quota-' + u.id, kind: 'quota', tone: 'err', who: u.login, href: toAccount(u.id) })
    if (u.lapsed) found.push({ key: 'lapsed-' + u.id, kind: 'lapsed', tone: 'warn', who: u.login, href: toAccount(u.id) })
  }
  return found.sort((a, b) => Number(b.tone === 'err') - Number(a.tone === 'err'))
}

/** The accounts that moved the most this month, the heaviest first. Those that moved nothing are not among them. */
export const heaviest = <T extends { bytes: number; login: string }>(users: T[], n: number): T[] =>
  users
    .filter((u) => u.bytes > 0)
    .sort((a, b) => b.bytes - a.bytes || a.login.localeCompare(b.login))
    .slice(0, n)
