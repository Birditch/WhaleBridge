'use client'
// Reads public hub capabilities (sign-in availability, invite mode, web domain) once per page load.
import { useSyncExternalStore } from 'react'
import type { Summary } from '@/lib/types'

interface State {
  data: Summary | null
  failed: boolean
}
const nothing: State = { data: null, failed: false }
let state = nothing
let loaded = false
const listeners = new Set<() => void>()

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

function subscribe(f: () => void) {
  listeners.add(f)
  if (!loaded) {
    loaded = true
    void read()
  }
  return () => {
    listeners.delete(f)
  }
}

export const useSummary = (): State => useSyncExternalStore(subscribe, () => state, () => nothing)
