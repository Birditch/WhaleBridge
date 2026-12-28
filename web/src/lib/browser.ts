'use client'
// What only the browser knows, read without a mismatch: the exported page is
// built with the fallback, and the real value follows right after hydration.
import { useEffect, useRef, useSyncExternalStore } from 'react'
import { DEFAULT_LOCALE, htmlLang, normalizeLocale, type Locale } from './locale'

const never = () => () => {}

export const useOrigin = (): string => useSyncExternalStore(never, () => location.origin, () => '')

/** The query of the address, or null while it is not known yet. */
export const useSearch = (): string | null => useSyncExternalStore<string | null>(never, () => location.search, () => null)

const onHash = (f: () => void) => {
  addEventListener('hashchange', f)
  return () => removeEventListener('hashchange', f)
}
/**
 * Names the tab. The exported page carries a title of its own, in the default language, and
 * the framework writes that one back when it takes over the <head>: after the page has put its
 * own name there, so the reader's language and the step they are on were lost. Whenever anything
 * else changes the title, the name is put back.
 */
export function useTitle(title: string): void {
  useEffect(() => {
    const put = () => {
      if (document.title !== title) document.title = title
    }
    put()
    const watch = new MutationObserver(put)
    watch.observe(document.head, { childList: true, subtree: true, characterData: true })
    return () => watch.disconnect()
  }, [title])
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

/**
 * Keeps a link to a place in the page (/guide#update) landing on that place. The page arrives
 * in the default language and changes to the reader's right after it has loaded, which moves
 * everything below it: by then the browser has already scrolled to where the place was. Once
 * the reader's language is on the page, and only if it was not there from the start, this goes
 * to the place again. Changing the language later moves nothing.
 */
export function useLanding(): void {
  const locale = useLocale()
  const landed = useRef(false)
  useEffect(() => {
    if (landed.current || locale !== readClientLocale()) return
    landed.current = true
    if (locale === DEFAULT_LOCALE) return
    let place: Element | null = null
    try {
      place = document.getElementById(decodeURIComponent(location.hash.slice(1)))
    } catch {
      // Not a name anything on the page could have.
    }
    place?.scrollIntoView({ block: 'start', behavior: 'instant' })
  }, [locale])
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
