'use client'
// Shared console state: signed-in identity, polled endpoint cache, live sync status, dialog, and toast.
import type { ReactNode } from 'react'
import { useSyncExternalStore } from 'react'
import { SHARED_MESSAGES } from '@/i18n/shared'
import { call as request, HubError, messageOf } from '@/lib/api'
import { currentLocale } from '@/lib/browser'
import type { Device, Me } from '@/lib/types'

export const ME = '/api/v1/me'
export const DEVICES = '/api/v1/devices'
export const SERVICES = '/api/v1/services/'
export const BILLING = '/api/v1/billing'
export const TRAFFIC = '/api/v1/traffic'
/** What happened to a device. How many follows. */
export const eventsOf = (id: string): string => `${DEVICES}/${encodeURIComponent(id)}/events?limit=`

export interface Slot<T> {
  data: T | null
  /** When data was read, by this computer's clock. */
  at: number
  error: string | null
  /** The hub says that there is no such thing, or no longer. */
  missing: boolean
}

export interface SheetSpec {
  title: string
  body: ReactNode
  yes: string
  tone: 'primary' | 'danger'
  /**
   * May throw: the message is shown and what was typed stays. What it returns,
   * if anything, takes the place of the form; otherwise the dialog closes.
   */
  submit: (form: FormData) => Promise<ReactNode | void>
}

interface State {
  me: Me | null
  /** Why the page could not start. */
  error: string | null
  /** The session has ended, or there was none. */
  out: boolean
  syncing: boolean
  syncedAt: number
  slots: Record<string, Slot<unknown>>
  toast: { text: string; n: number } | null
  sheet: (SheetSpec & { id: number }) | null
}

const first: State = { me: null, error: null, out: false, syncing: false, syncedAt: 0, slots: {}, toast: null, sheet: null }
let state = first
const listeners = new Set<() => void>()

function set(change: Partial<State>) {
  state = { ...state, ...change }
  listeners.forEach((f) => f())
}
const subscribe = (f: () => void) => {
  listeners.add(f)
  return () => {
    listeners.delete(f)
  }
}

export const useHub = (): State => useSyncExternalStore(subscribe, () => state, () => first)

const EMPTY: Slot<never> = { data: null, at: 0, error: null, missing: false }
const slotOf = (s: State, path: string) => s.slots[path] ?? EMPTY
export const useSlot = <T>(path: string): Slot<T> => slotOf(useHub(), path) as Slot<T>

export const hasData = (path: string): boolean => slotOf(state, path).data !== null

const NONE: Device[] = []
export const useDevices = (): Device[] => useSlot<{ devices: Device[] }>(DEVICES).data?.devices ?? NONE

/** Who is signed in. Only for what is shown once somebody is. */
export function useMe(): Me {
  const { me } = useHub()
  if (!me) throw new Error('nobody is signed in')
  return me
}

// --- Reading ---------------------------------------------------------------------

function ended() {
  clearTimeout(timer)
  turn++
  meAt = 0
  set({ out: true, me: null, syncing: false, slots: {}, sheet: null })
}

export async function call<T>(method: string, path: string, body?: unknown, wait?: number): Promise<T> {
  try {
    return await request<T>(method, path, body, wait)
  } catch (e) {
    if (e instanceof HubError && e.status === 401) {
      ended()
      throw new HubError(SHARED_MESSAGES[currentLocale()].common.sessionExpired, 401, e.code)
    }
    throw e
  }
}

const turns = new Map<string, number>()
/** Reads an address again. Of several reads under way, only the last one counts. */
export async function load(path: string): Promise<void> {
  const mine = (turns.get(path) ?? 0) + 1
  turns.set(path, mine)
  let next: Slot<unknown>
  try {
    next = { data: await call<unknown>('GET', path), at: Date.now(), error: null, missing: false }
  } catch (e) {
    next = { ...slotOf(state, path), error: messageOf(e), missing: e instanceof HubError && e.status === 404 }
  }
  if (mine === turns.get(path) && !state.out) set({ slots: { ...state.slots, [path]: next } })
}

const EVERY = 10000
/** What is added up by the hour, or only grows at one end, is not read again at every turn. */
const CALM = /\/(traffic|events|timeline)\?/
const CALM_MS = 30000
const fresh = (path: string): boolean => {
  const s = slotOf(state, path)
  return CALM.test(path) && !s.error && Date.now() - s.at < CALM_MS
}
const ME_FRESH_MS = 4500
let timer: ReturnType<typeof setTimeout> | undefined
let turn = 0
let meAt = 0
/** What the view on screen reads, decided anew at every turn. */
let needs: (me: Me) => string[] = () => []

function schedule() {
  clearTimeout(timer)
  if (!state.out && state.me && needs(state.me).length > 0 && !document.hidden) {
    timer = setTimeout(() => void poll(), EVERY)
  }
}

export async function poll(force = false): Promise<void> {
  clearTimeout(timer)
  if (state.out || !state.me) return
  const paths = needs(state.me)
  if (paths.length === 0 && !force) return
  if (!force && document.hidden && paths.every(hasData)) return
  const mine = ++turn
  set({ syncing: true })
  const tasks: Promise<unknown>[] = paths.filter((p) => force || !fresh(p)).map(load)
  if (force || Date.now() - meAt >= ME_FRESH_MS) {
    tasks.push(
      call<Me>('GET', ME).then(
        (me) => {
          if (!state.out && mine === turn) {
            meAt = Date.now()
            set({ me })
          }
        },
        () => {},
      ),
    )
  }
  await Promise.all(tasks)
  if (state.out || mine !== turn) return
  set({ syncing: false, syncedAt: Date.now() })
  schedule()
}

/** Finds out who is signed in. The page starts reading once it knows. */
export async function start(): Promise<void> {
  try {
    const me = await call<Me>('GET', ME)
    meAt = Date.now()
    set({ me, error: null, syncedAt: Date.now() })
  } catch (e) {
    if (!state.out) set({ error: messageOf(e) })
  }
}

/** Runs a console for as long as its page is there. */
export function run(what: (me: Me) => string[]): () => void {
  needs = what
  const seen = () => {
    if (document.hidden) clearTimeout(timer)
    else void poll()
  }
  document.addEventListener('visibilitychange', seen)
  void start()
  return () => {
    clearTimeout(timer)
    turn++
    document.removeEventListener('visibilitychange', seen)
  }
}

// --- Speaking --------------------------------------------------------------------

export const toast = (text: string): void => set({ toast: { text, n: (state.toast?.n ?? 0) + 1 } })

let sheets = 0
export const ask = (sheet: SheetSpec): void => set({ sheet: { ...sheet, id: ++sheets } })
/** Closes the dialog; with an id, only if it is still that one. */
export const dismiss = (id?: number): void => {
  if (state.sheet && (id === undefined || id === state.sheet.id)) set({ sheet: null })
}

/** Reads a view and who is signed in again, at once, then resets the poll interval. */
export async function refresh(path: string): Promise<void> {
  const mine = ++turn
  clearTimeout(timer)
  set({ syncing: true })
  await Promise.all([
    load(path),
    call<Me>('GET', ME).then(
      (me) => {
        if (!state.out && mine === turn) {
          meAt = Date.now()
          set({ me })
        }
      },
      () => {},
    ),
  ])
  if (!state.out && mine === turn) {
    set({ syncing: false, syncedAt: Date.now() })
    schedule()
  }
}

/** After a mutation: shows what it changed, and says that it is done. */
export async function done(text: string, path = DEVICES): Promise<void> {
  await refresh(path)
  if (!state.out) toast(text)
}

export async function copy(text: string, said: string, from?: { reveal?: () => void; pre: () => HTMLElement | null }) {
  const m = SHARED_MESSAGES[currentLocale()].common
  try {
    await navigator.clipboard.writeText(text)
    toast(said)
  } catch {
    from?.reveal?.()
    const pre = from?.pre()
    if (pre) getSelection()?.selectAllChildren(pre)
    toast(pre ? m.copyManualSelected : m.copyManualOpenService)
  }
}
