// Pure helpers of the approval page.
import type { Request } from './types.ts'

/** A code as people type it: any case, with or without the dash. */
export const tidy = (v: string): string => {
  const c = v.toUpperCase().replace(/[\s-]/g, '')
  return c.length === 8 ? c.slice(0, 4) + '-' + c.slice(4) : c
}

/** Whether approving means the same thing in both answers. */
export const same = (a: Request, b: Request): boolean => {
  const f = (q: Request) => JSON.stringify([q.blocked, q.place?.kind, q.place?.name, q.place?.services, q.place?.seen])
  return f(a) === f(b)
}

/**
 * What to say above a request that was read again after an answer was turned down. When the request now carries the
 * very reason the answer was turned down for, the page says it there, and saying it above as well would say it twice.
 */
export const above = (q: Request, notice: string): string => (notice === q.blocked ? '' : notice)
