// Traffic over time: what to ask the hub for, and how its answer is laid out as columns.
import { stamp } from './format.ts'
import type { Look } from './routes.ts'
import type { Moved, Traffic } from './types.ts'

const HOUR = 3600_000
const DAY = 24 * HOUR
const LONG = { hour: HOUR, day: DAY }

export const relayed = (m: Moved): number => m.up + m.down
export const directly = (m: Moved): number => m.directUp + m.directDown

/** The day a moment is in, as UTC counts them. The hub adds days up that way, and months with them. */
export const utcDay = (v: string | number): string => new Date(v).toISOString().slice(0, 10)

/** The day so many days later. */
export const dayAfter = (day: string, n = 1): string => utcDay(Date.parse(day) + n * DAY)

/** Where the answer to a look comes from. */
export function trafficPath(base: string, look: Look): string {
  const q = new URLSearchParams({ span: look.span })
  if (look.day) {
    q.set('from', look.day + 'T00:00:00Z')
    q.set('to', dayAfter(look.day) + 'T00:00:00Z')
  }
  for (const k of ['user', 'device', 'service'] as const) if (look[k]) q.set(k, look[k])
  if (look.all) q.set('limit', '100')
  return base + '?' + q
}

/** The traffic on the page of a device: the last day, or the last month of one that is no longer there. */
export const lately = (id: string, gone: boolean): Look => ({ span: gone ? 'day' : 'hour', device: id })

const two = (n: number) => String(n).padStart(2, '0')
const date = (t: Date) => `${two(t.getMonth() + 1)}-${two(t.getDate())}`
const clock = (t: Date) => `${two(t.getHours())}:${two(t.getMinutes())}`

/** What one stretch is called: an hour by the clock of whoever looks, a day by its date in UTC. */
export function stretchName(at: string, span: Traffic['span']): string {
  if (span === 'day') return utcDay(at)
  const t = new Date(at)
  return `${date(t)} ${clock(t)}–${clock(new Date(t.getTime() + HOUR))}`
}

/** How many of the first stretches were over before anything was written down. */
export function unkept(t: Pick<Traffic, 'series' | 'since' | 'span'>): number {
  const since = stamp(t.since)
  const n = t.series.findIndex((p) => stamp(p.at) + LONG[t.span] > since)
  return n < 0 ? t.series.length : n
}

/** Whether writing down began in the middle of a stretch, so that only the rest of it is known. */
export const partly = (at: string, t: Pick<Traffic, 'since' | 'span'>): boolean =>
  stamp(at) < stamp(t.since) && stamp(at) + LONG[t.span] > stamp(t.since)

/** Whether a stretch is still going on. */
export const unfinished = (at: string, span: Traffic['span'], now: number): boolean => stamp(at) + LONG[span] > now

/** The stretch in which the most moved, or -1 when nothing did. */
export function busiest(series: Traffic['series'], of: (m: Moved) => number): number {
  let best = -1
  let most = 0
  series.forEach((p, i) => {
    if (of(p) > most) {
      most = of(p)
      best = i
    }
  })
  return best
}

const UNITS = ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB']

/** An axis from nothing to at least max, with round numbers of one unit on it. */
export function scale(max: number): { top: number; ticks: { at: number; label: string }[] } {
  let unit = 0
  let v = max
  while (v >= 1024 && unit < UNITS.length - 1) {
    v /= 1024
    unit++
  }
  if (!(v > 0)) return { top: 1, ticks: [{ at: 0, label: '0' }] }
  const rough = v / 4
  const power = 10 ** Math.floor(Math.log10(rough))
  const step = [1, 2, 5, 10].map((n) => n * power).find((n) => n >= rough * (1 - 1e-9)) ?? rough
  const n = Math.ceil(v / step - 1e-9)
  const one = 1024 ** unit
  return {
    top: n * step * one,
    ticks: Array.from({ length: n + 1 }, (_, i) => ({ at: i * step * one, label: i ? `${+(i * step).toPrecision(6)} ${UNITS[unit]}` : '0' })),
  }
}

/** Which stretches are named under the columns, so that no name runs into the next. width is that of all columns. */
export function marks(series: Traffic['series'], span: Traffic['span'], width: number, room = 50): { i: number; label: string }[] {
  const each = width / series.length
  if (span === 'day') {
    // Counted from the end: the latest day always has its name.
    const every = Math.max(1, Math.ceil(room / each))
    return series.flatMap((p, i) => ((series.length - 1 - i) % every ? [] : [{ i, label: utcDay(p.at).slice(5) }]))
  }
  const every = [1, 2, 3, 4, 6, 12].find((n) => n * each >= room) ?? 24
  return series.flatMap((p, i) => {
    const t = new Date(p.at)
    if (t.getHours() % every) return []
    return [{ i, label: t.getHours() ? clock(t) : date(t) }]
  })
}
