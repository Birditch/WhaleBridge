'use client'
// What only the browser knows, read without a mismatch: the exported page is
// built with the fallback, and the real value follows right after hydration.
import { useSyncExternalStore } from 'react'

const never = () => () => {}

export const useOrigin = (): string => useSyncExternalStore(never, () => location.origin, () => '')

/** The query of the address, or null while it is not known yet. */
export const useSearch = (): string | null => useSyncExternalStore<string | null>(never, () => location.search, () => null)

const onHash = (f: () => void) => {
  addEventListener('hashchange', f)
  return () => removeEventListener('hashchange', f)
}
/** The part after #, or null while it is not known yet. '#main' is the skip link, not an address. */
let last = ''
const hash = () => (location.hash === '#main' ? last : (last = location.hash))
export const useHash = (): string | null => useSyncExternalStore<string | null>(onHash, hash, () => null)

const themes = new Set<() => void>()
const onTheme = (f: () => void) => {
  themes.add(f)
  return () => themes.delete(f)
}
export const useTheme = (): string =>
  useSyncExternalStore(onTheme, () => document.documentElement.dataset.theme ?? '', () => '')

export function setTheme(theme: string): void {
  const root = document.documentElement
  if (theme) root.dataset.theme = theme
  else delete root.dataset.theme
  try {
    localStorage.setItem('wb-theme', theme)
  } catch {
    // Not allowed to remember it: it still holds for this page.
  }
  themes.forEach((f) => f())
}

/** For a document that did not come with the script in the head of the others. */
export function restoreTheme(): void {
  try {
    setTheme(localStorage.getItem('wb-theme') ?? '')
  } catch {
    // Nothing remembered: the system decides.
  }
}

/** A page brought back by the back button shows what was true when it was left: load it again. */
export function reloadWhenRestored(): () => void {
  const f = (e: PageTransitionEvent) => {
    if (e.persisted) location.reload()
  }
  addEventListener('pageshow', f)
  return () => removeEventListener('pageshow', f)
}
