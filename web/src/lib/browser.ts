'use client'
// What only the browser knows, read without a mismatch: the exported page is
// built with the fallback, and the real value follows right after hydration.
import { useSyncExternalStore } from 'react'
import { DEFAULT_LOCALE, htmlLang, normalizeLocale, type Locale } from './locale'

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

// --- Theme -----------------------------------------------------------------------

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

// --- Locale ----------------------------------------------------------------------

const locales = new Set<() => void>()
const onLocale = (f: () => void) => {
  locales.add(f)
  return () => locales.delete(f)
}

function readClientLocale(): Locale {
  if (typeof document === 'undefined') return DEFAULT_LOCALE
  const fromDom = normalizeLocale(document.documentElement.dataset.lang)
  if (fromDom) return fromDom
  try {
    const stored = normalizeLocale(localStorage.getItem('wb-lang'))
    if (stored) return stored
  } catch {
    // Storage blocked: fall back to browser language.
  }
  if (typeof navigator !== 'undefined') {
    const fromNav = normalizeLocale(navigator.language)
    if (fromNav) return fromNav
  }
  return DEFAULT_LOCALE
}

export const useLocale = (): Locale => useSyncExternalStore(onLocale, readClientLocale, () => DEFAULT_LOCALE)

export function currentLocale(): Locale {
  return readClientLocale()
}

export function setLocale(locale: Locale): void {
  const root = document.documentElement
  root.dataset.lang = locale
  root.lang = htmlLang(locale)
  try {
    localStorage.setItem('wb-lang', locale)
  } catch {
    // Not allowed to remember it: it still holds for this page.
  }
  locales.forEach((f) => f())
}

/** For a document that did not come with the script in the head of the others. */
export function restoreTheme(): void {
  try {
    setTheme(localStorage.getItem('wb-theme') ?? '')
  } catch {
    // Nothing remembered: the system decides.
  }
}

export function restorePreferences(): void {
  restoreTheme()
  setLocale(readClientLocale())
}

/** A page brought back by the back button shows what was true when it was left: load it again. */
export function reloadWhenRestored(): () => void {
  const f = (e: PageTransitionEvent) => {
    if (e.persisted) location.reload()
  }
  addEventListener('pageshow', f)
  return () => removeEventListener('pageshow', f)
}
