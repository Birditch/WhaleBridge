// What wants a look among the devices of an account, and the order they are shown in.
import { DEFAULT_LOCALE, type Locale } from './locale.ts'
import { expiry, presence, verdict, type Tone } from './meaning.ts'
import { toDevice, toService } from './routes.ts'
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
