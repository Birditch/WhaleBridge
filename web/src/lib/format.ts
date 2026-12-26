// Numbers and times as the pages write them. Nothing here reads a clock of
// its own: the caller passes the time, already corrected to the server's.
import { DEFAULT_LOCALE, intlLocale, type Locale } from './locale.ts'

/** Milliseconds since the epoch, or 0 for anything that is not a time. */
export const stamp = (v: string | null | undefined): number => {
  const t = Date.parse(v || '')
  return t > 0 ? t : 0
}

const two = (n: number) => String(n).padStart(2, '0')

export const day = (v: string | number): string => {
  const t = new Date(v)
  return `${t.getFullYear()}-${two(t.getMonth() + 1)}-${two(t.getDate())}`
}

export const time = (v: string | number): string => {
  const t = new Date(v)
  return `${day(v)} ${two(t.getHours())}:${two(t.getMinutes())}`
}

/** A length of time, in seconds, in one unit. */
export const span = (s: number, locale: Locale = DEFAULT_LOCALE): string => {
  if (locale === 'en') {
    if (s < 60) return 'less than 1 min'
    if (s < 3600) {
      const m = Math.floor(s / 60)
      return `${m} min`
    }
    if (s < 86400) {
      const h = Math.floor(s / 3600)
      return `${h} ${h === 1 ? 'hr' : 'hrs'}`
    }
    const d = Math.floor(s / 86400)
    return `${d} ${d === 1 ? 'day' : 'days'}`
  }
  return s < 60
    ? '不到 1 分钟'
    : s < 3600
      ? `${Math.floor(s / 60)} 分钟`
      : s < 86400
        ? `${Math.floor(s / 3600)} 小时`
        : `${Math.floor(s / 86400)} 天`
}

export const elapsed = (v: string | null, now: number): number => Math.max(0, (now - stamp(v)) / 1000)

export const ago = (v: string | null, now: number, locale: Locale = DEFAULT_LOCALE): string => {
  const s = elapsed(v, now)
  if (locale === 'en') return s < 60 ? 'just now' : span(s, 'en') + ' ago'
  return s < 60 ? '刚刚' : span(s, 'zh') + '前'
}

export const ms = (v: number, locale: Locale = DEFAULT_LOCALE): string => {
  if (v < 0.1) return locale === 'en' ? '< 0.1 ms' : '小于 0.1 ms'
  return (v < 100 ? +v.toFixed(1) : Math.round(v)) + ' ms'
}

const UNITS = ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB']

export const size = (bytes: number): string => {
  let v = bytes || 0
  let i = 0
  while (v >= 1024 && i < 5) {
    v /= 1024
    i++
  }
  return (i && v < 100 ? v.toFixed(1) : Math.round(v)) + ' ' + UNITS[i]
}

export const num = (v: number, locale: Locale = DEFAULT_LOCALE): string =>
  Number(v || 0).toLocaleString(intlLocale(locale))

export const localeDate = (v: string | number, locale: Locale = DEFAULT_LOCALE): string =>
  new Date(v).toLocaleDateString(intlLocale(locale))

export const clockTime = (v: string | number, locale: Locale = DEFAULT_LOCALE): string =>
  new Date(v).toLocaleTimeString(intlLocale(locale), { hour: '2-digit', minute: '2-digit' })
