// The addresses inside /app and /admin, which live after the #, and the way back from signing in.
export type AccountRoute =
  | { view: 'list' }
  | { view: 'device'; id: string }
  | { view: 'service'; id: string }
  | { view: 'keys' }
  | { view: 'billing'; order?: string }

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
  // Somebody coming back from paying brings the number of the order: #/billing?order=…
  const [page, query] = a.split('?')
  if (page === 'billing') {
    const order = new URLSearchParams(query).get('order')
    return order ? { view: 'billing', order } : { view: 'billing' }
  }
  if (a === 'd' && id) return { view: 'device', id }
  if (a === 's' && id) return { view: 'service', id }
  return { view: 'list' }
}

export type OperatorView = 'overview' | 'users' | 'orders' | 'devices' | 'audit'

export function operatorRoute(hash: string): OperatorView {
  const [a] = parts(hash)
  return a === 'users' || a === 'orders' || a === 'devices' || a === 'audit' ? a : 'overview'
}

export const toDevice = (id: string): string => '#/d/' + encodeURIComponent(id)
export const toService = (id: string): string => '#/s/' + encodeURIComponent(id)

/** Signing in with GitHub, coming back to this path of the hub. */
export const signin = (path: string): string => '/auth/github?next=' + encodeURIComponent(path)
