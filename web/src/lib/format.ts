// Numbers and times as the pages write them. Nothing here reads a clock of
// its own: the caller passes the time, already corrected to the server's.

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
export const span = (s: number): string =>
  s < 60
    ? '不到 1 分钟'
    : s < 3600
      ? `${Math.floor(s / 60)} 分钟`
      : s < 86400
        ? `${Math.floor(s / 3600)} 小时`
        : `${Math.floor(s / 86400)} 天`

export const elapsed = (v: string | null, now: number): number => Math.max(0, (now - stamp(v)) / 1000)

export const ago = (v: string | null, now: number): string => {
  const s = elapsed(v, now)
  return s < 60 ? '刚刚' : span(s) + '前'
}

export const ms = (v: number): string =>
  (v < 0.1 ? '小于 0.1' : v < 100 ? +v.toFixed(1) : Math.round(v)) + ' ms'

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

export const num = (v: number): string => Number(v || 0).toLocaleString('zh-CN')
