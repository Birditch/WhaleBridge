// The addresses inside /app and /admin, which live after the #, and the way back from signing in.
export type AccountRoute =
  | { view: 'list' }
  | { view: 'device'; id: string }
  | { view: 'service'; id: string }
  | { view: 'keys' }

const parts = (hash: string): [string, string] => {
  const [, a = '', b = ''] = hash.split('/')
  let id = b
  try {
    id = decodeURIComponent(b)
  } catch {
    // Not an encoding of anything: taken as it is, and found to name nothing.
  }
  return [a, id]
}

export function accountRoute(hash: string): AccountRoute {
  const [a, id] = parts(hash)
  if (a === 'keys') return { view: 'keys' }
  if (a === 'd' && id) return { view: 'device', id }
  if (a === 's' && id) return { view: 'service', id }
  return { view: 'list' }
}

export type OperatorView = 'overview' | 'users' | 'devices' | 'audit'

export function operatorRoute(hash: string): OperatorView {
  const [a] = parts(hash)
  return a === 'users' || a === 'devices' || a === 'audit' ? a : 'overview'
}

/** Where an address from when the operator's views were part of /app leads now. */
export function forwarded(hash: string): string | null {
  const m = /^#\/admin(?:\/(.*))?$/.exec(hash)
  return m ? '/admin#/' + (m[1] ?? '') : null
}

export const toDevice = (id: string): string => '#/d/' + encodeURIComponent(id)
export const toService = (id: string): string => '#/s/' + encodeURIComponent(id)

/** Signing in with GitHub, coming back to this path of the hub. */
export const signin = (path: string): string => '/auth/github?next=' + encodeURIComponent(path)
