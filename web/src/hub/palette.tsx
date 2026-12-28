'use client'
// Global Cmd/Ctrl+K command palette for instant navigation and quick actions.
// Receives route-specific items via props so /app and /admin stay strictly isolated.
import { useEffect, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent, type ReactNode } from 'react'
import { useSharedI18n } from '@/i18n/use-i18n'
import { setTheme, useTheme } from '@/lib/browser'
import type { Tone } from '@/lib/meaning'
import { GlobeIcon, MoonIcon, SearchIcon, SunIcon, XIcon } from '@/parts/icons'

export interface PaletteItem {
  id: string
  group: string
  title: string
  subtitle?: string
  keywords?: string
  badge?: string
  tone?: Tone
  icon?: ReactNode
  href?: string
  run?: () => void
}

export function Palette({ open, onClose, items }: { open: boolean; onClose: () => void; items: PaletteItem[] }) {
  const { locale, t, setLocale } = useSharedI18n()
  const theme = useTheme()
  const dlg = useRef<HTMLDialogElement>(null)
  const input = useRef<HTMLInputElement>(null)
  const [query, setQuery] = useState('')
  const [idx, setIdx] = useState(0)

  const allItems = useMemo<PaletteItem[]>(() => {
    const nextTheme = theme === '' ? 'light' : theme === 'light' ? 'dark' : ''
    const nextLang = locale === 'zh' ? 'en' : 'zh'
    return [
      ...items,
      {
        id: '__theme',
        group: t.palette.groupPrefs,
        title: t.palette.switchTheme,
        icon: theme === 'dark' ? <SunIcon className="icon-sm" /> : <MoonIcon className="icon-sm" />,
        keywords: 'theme dark light auto 外观 浅色 深色',
        run: () => setTheme(nextTheme),
      },
      {
        id: '__lang',
        group: t.palette.groupPrefs,
        title: t.palette.switchLang,
        icon: <GlobeIcon className="icon-sm" />,
        keywords: 'language english chinese 中文 英文 语言',
        run: () => setLocale(nextLang),
      },
    ]
  }, [items, theme, locale, t, setLocale])

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase()
    if (!q) return allItems
    const terms = q.split(/\s+/)
    return allItems.filter((item) => {
      const hay = `${item.title} ${item.subtitle ?? ''} ${item.group} ${item.keywords ?? ''}`.toLowerCase()
      return terms.every((term) => hay.includes(term))
    })
  }, [allItems, query])

  const activeIdx = filtered.length ? Math.min(idx, filtered.length - 1) : -1

  useLayoutEffect(() => {
    const d = dlg.current
    if (!d) return
    if (open && !d.open) {
      d.showModal()
      input.current?.focus()
    } else if (!open && d.open) {
      d.close()
    }
  }, [open])

  function execute(item: PaletteItem) {
    onClose()
    if (item.run) {
      item.run()
    } else if (item.href) {
      if (item.href.startsWith('#')) location.hash = item.href
      else location.assign(item.href)
    }
  }

  function onKeyDown(e: KeyboardEvent<HTMLInputElement>) {
    if (!filtered.length) return
    if (e.key === 'ArrowDown') {
      e.preventDefault()
      setIdx((i) => (i + 1) % filtered.length)
    } else if (e.key === 'ArrowUp') {
      e.preventDefault()
      setIdx((i) => (i - 1 + filtered.length) % filtered.length)
    } else if (e.key === 'Home') {
      e.preventDefault()
      setIdx(0)
    } else if (e.key === 'End') {
      e.preventDefault()
      setIdx(filtered.length - 1)
    } else if (e.key === 'Enter' && activeIdx >= 0) {
      e.preventDefault()
      const target = filtered[activeIdx]
      if (target) execute(target)
    }
  }

  // Group filtered items while preserving order
  const groups = useMemo(() => {
    const out: { name: string; entries: { item: PaletteItem; flatIndex: number }[] }[] = []
    const byName = new Map<string, { name: string; entries: { item: PaletteItem; flatIndex: number }[] }>()
    filtered.forEach((item, flatIndex) => {
      let g = byName.get(item.group)
      if (!g) {
        g = { name: item.group, entries: [] }
        byName.set(item.group, g)
        out.push(g)
      }
      g.entries.push({ item, flatIndex })
    })
    return out
  }, [filtered])

  if (!open) return null

  return (
    <dialog
      ref={dlg}
      className="palette-dlg"
      aria-label={t.palette.trigger}
      onClick={(e) => {
        if (e.target === dlg.current) onClose()
      }}
      onClose={onClose}
    >
      <div className="palette-head">
        <SearchIcon className="icon-sm" />
        <input
          ref={input}
          type="text"
          value={query}
          onChange={(e) => {
            setQuery(e.target.value)
            setIdx(0)
          }}
          onKeyDown={onKeyDown}
          placeholder={t.palette.placeholder}
          aria-label={t.palette.placeholder}
          autoComplete="off"
          spellCheck={false}
        />
        {query && (
          <button
            type="button"
            className="ghost icon"
            aria-label={t.common.clear}
            onClick={() => {
              setQuery('')
              setIdx(0)
              input.current?.focus()
            }}
          >
            <XIcon className="icon-xs" />
          </button>
        )}
        <button type="button" className="ghost icon" aria-label={t.palette.hintClose} onClick={onClose}>
          <span className="kbd">Esc</span>
        </button>
      </div>

      <div className="palette-body" role="listbox">
        {groups.length === 0 ? (
          <p className="palette-empty dim">{t.palette.empty}</p>
        ) : (
          groups.map((g) => (
            <div key={g.name} className="palette-group">
              <div className="palette-group-title">{g.name}</div>
              <ul>
                {g.entries.map(({ item, flatIndex }) => {
                  const selected = flatIndex === activeIdx
                  return (
                    <li key={item.id}>
                      <button
                        type="button"
                        role="option"
                        aria-selected={selected}
                        className={selected ? 'palette-item active' : 'palette-item'}
                        onMouseEnter={() => setIdx(flatIndex)}
                        onClick={() => execute(item)}
                      >
                        {item.icon && <span className="palette-item-icon">{item.icon}</span>}
                        <span className="palette-item-copy">
                          <b>{item.title}</b>
                          {item.subtitle && <small>{item.subtitle}</small>}
                        </span>
                        {item.badge && (
                          <span className={'pill' + (item.tone && item.tone !== 'off' ? ' ' + item.tone : '')}>{item.badge}</span>
                        )}
                      </button>
                    </li>
                  )
                })}
              </ul>
            </div>
          ))
        )}
      </div>

      <div className="palette-foot">
        <span>
          <span className="kbd">↑</span> <span className="kbd">↓</span> {t.palette.hintNav}
        </span>
        <span>
          <span className="kbd">↵</span> {t.palette.hintSelect}
        </span>
        <span>
          <span className="kbd">Esc</span> {t.palette.hintClose}
        </span>
      </div>
    </dialog>
  )
}

/** Binds Cmd+K / Ctrl+K globally when a palette is active on the page. */
export function usePaletteHotkey(onToggle: () => void) {
  useEffect(() => {
    const onKey = (e: globalThis.KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault()
        onToggle()
      }
    }
    addEventListener('keydown', onKey)
    return () => removeEventListener('keydown', onKey)
  }, [onToggle])
}
