'use client'
// The state both consoles work from: who is signed in, and the last answer of
// every address the current view needs. One page load has one of these.
import type { ReactNode } from 'react'
import { useSyncExternalStore } from 'react'
import { call as request, HubError, messageOf } from '@/lib/api'
import type { Device, Me } from '@/lib/types'

export const ME = '/api/v1/me'
export const DEVICES = '/api/v1/devices'
export const SERVICES = '/api/v1/services/'

export interface Slot<T> {
  data: T | null
  /** When data was read, by this computer's clock. */
  at: number
  error: string | null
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
  slots: Record<string, Slot<unknown>>
  toast: { text: string; n: number } | null
  sheet: (SheetSpec & { id: number }) | null
}

const first: State = { me: null, error: null, out: false, slots: {}, toast: null, sheet: null }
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

const EMPTY: Slot<never> = { data: null, at: 0, error: null }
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
  set({ out: true, me: null, slots: {}, sheet: null })
}

export async function call<T>(method: string, path: string, body?: unknown, wait?: number): Promise<T> {
  try {
    return await request<T>(method, path, body, wait)
  } catch (e) {
    if (e instanceof HubError && e.status === 401) {
      ended()
      throw new HubError('登录已过期，请重新登录。', 401, e.code)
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
    next = { data: await call<unknown>('GET', path), at: Date.now(), error: null }
  } catch (e) {
    next = { ...slotOf(state, path), error: messageOf(e) }
  }
  if (mine === turns.get(path) && !state.out) set({ slots: { ...state.slots, [path]: next } })
}

const EVERY = 10000
let timer: ReturnType<typeof setTimeout> | undefined
let turn = 0
/** What the view on screen reads, decided anew at every turn. */
let needs: (me: Me) => string[] = () => []

export async function poll(): Promise<void> {
  clearTimeout(timer)
  if (state.out || !state.me) return
  const paths = needs(state.me)
  if (document.hidden && paths.every(hasData)) return
  const mine = ++turn
  await Promise.all([
    ...paths.map(load),
    call<Me>('GET', ME).then(
      (me) => set({ me }),
      () => {},
    ),
  ])
  if (state.out || mine !== turn) return
  timer = setTimeout(poll, EVERY)
}

/** Finds out who is signed in. The page starts reading once it knows. */
export async function start(): Promise<void> {
  try {
    set({ me: await call<Me>('GET', ME), error: null })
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

/** After a change: shows it as the hub sees it, and says so. */
export async function done(text: string, path = DEVICES): Promise<void> {
  await load(path)
  if (state.out) return
  toast(text)
  void poll()
}

export async function copy(text: string, said: string, from?: { reveal?: () => void; pre: () => HTMLElement | null }) {
  try {
    await navigator.clipboard.writeText(text)
    toast(said)
  } catch {
    from?.reveal?.()
    const pre = from?.pre()
    if (pre) getSelection()?.selectAllChildren(pre)
    toast(
      pre
        ? '浏览器不允许自动复制，内容已选中，请手动复制。'
        : '浏览器不允许自动复制，请打开服务页面手动复制。',
    )
  }
}
