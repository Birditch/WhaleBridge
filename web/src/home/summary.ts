'use client'
// The public figures of this hub, read once for the whole page and again every 30 seconds.
import { useSyncExternalStore } from 'react'
import type { Summary } from '@/lib/types'

interface State {
  data: Summary | null
  failed: boolean
}
const nothing: State = { data: null, failed: false }
let state = nothing
const listeners = new Set<() => void>()
let timer: ReturnType<typeof setInterval> | undefined

const set = (next: State) => {
  state = next
  listeners.forEach((f) => f())
}

async function read() {
  try {
    const r = await fetch('/api/v1/public/summary', { cache: 'no-store', signal: AbortSignal.timeout(8000) })
    if (!r.ok) throw new Error(String(r.status))
    set({ data: (await r.json()) as Summary, failed: false })
  } catch {
    set({ data: state.data, failed: true })
  }
}
const whenSeen = () => {
  if (!document.hidden) void read()
}

function subscribe(f: () => void) {
  listeners.add(f)
  if (listeners.size === 1) {
    void read()
    timer = setInterval(whenSeen, 30000)
    document.addEventListener('visibilitychange', whenSeen)
  }
  return () => {
    listeners.delete(f)
    if (listeners.size) return
    clearInterval(timer)
    document.removeEventListener('visibilitychange', whenSeen)
  }
}

export const useSummary = (): State => useSyncExternalStore(subscribe, () => state, () => nothing)
