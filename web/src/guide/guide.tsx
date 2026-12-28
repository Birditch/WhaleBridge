'use client'
// The guide: how whale is used, one step after the other, every command ready to copy,
// with a live reading progress indicator and instant keyword search across all steps.
import { useEffect, useMemo, useRef, useState, useSyncExternalStore, type KeyboardEvent, type ReactNode } from 'react'
import { GUIDE_MESSAGES, type Block, type Section, type Tab, type TabId } from '@/i18n/guide'
import { useMessages, useSharedI18n } from '@/i18n/use-i18n'
import { HeaderEnter, Source } from '@/home/live'
import { useSummary } from '@/home/summary'
import { useLanding, useOrigin, useTitle } from '@/lib/browser'
import { installCommand, loginCommand } from '@/lib/commands'
import { leaves, pieces } from '@/lib/rich'
import { Brand } from '@/parts/brand'
import { CopyCommand } from '@/parts/command'
import { Footer } from '@/parts/footer'
import { AlertIcon, ArrowRightIcon, ExternalIcon, SearchIcon, XIcon } from '@/parts/icons'
import { LangToggle, ThemeToggle } from '@/parts/theme'

function Rich({ text }: { text: string }): ReactNode {
  return pieces(text).map((p, i) => {
    switch (p.kind) {
      case 'code':
        return <code key={i}>{p.text}</code>
      case 'bold':
        return <b key={i}>{p.text}</b>
      case 'link':
        return leaves(p.href!) ? (
          <a key={i} href={p.href} target="_blank" rel="noopener noreferrer">
            {p.text}
          </a>
        ) : (
          <a key={i} href={p.href}>
            {p.text}
          </a>
        )
      default:
        return p.text
    }
  })
}

const never = () => () => {}
const useLikely = (): TabId =>
  useSyncExternalStore<TabId>(never, () => (/Windows/i.test(navigator.userAgent) ? 'windows' : 'script'), () => 'script')

function sectionSearchText(s: Section): string {
  const walk = (blocks: Block[]): string[] =>
    blocks.flatMap((b) => {
      switch (b.kind) {
        case 'p':
        case 'h':
        case 'cmd':
          return [b.text]
        case 'list':
          return b.items
        case 'table':
          return [...b.head, ...b.rows.flat()]
        case 'cmds':
          return b.items.flatMap((i) => [i.what, i.command, i.note ?? ''])
        case 'note':
        case 'noweb':
          return [b.title, b.text]
        case 'tabs':
          return b.tabs.flatMap((t) => [t.label, ...walk(t.blocks)])
        case 'links':
          return b.items.flatMap((i) => [i.label, i.note])
      }
    })
  return [s.title, s.short ?? '', s.lead ?? '', ...walk(s.blocks)].join(' ').toLowerCase()
}

function Tabs({ label, tabs, render }: { label: string; tabs: Tab[]; render: (b: Block, key: string) => ReactNode }) {
  const likely = useLikely()
  const [chosen, choose] = useState<TabId | null>(null)
  const buttons = useRef<(HTMLButtonElement | null)[]>([])
  const active = tabs.find((t) => t.id === (chosen ?? likely)) ?? tabs[0]!

  function onKeyDown(e: KeyboardEvent<HTMLButtonElement>, index: number) {
    let next = -1
    if (e.key === 'ArrowRight' || e.key === 'ArrowDown') next = (index + 1) % tabs.length
    else if (e.key === 'ArrowLeft' || e.key === 'ArrowUp') next = (index - 1 + tabs.length) % tabs.length
    else if (e.key === 'Home') next = 0
    else if (e.key === 'End') next = tabs.length - 1
    if (next < 0) return
    e.preventDefault()
    choose(tabs[next]!.id)
    buttons.current[next]?.focus()
  }

  return (
    <div className="g-tabs">
      <div className="g-tablist" role="tablist" aria-label={label}>
        {tabs.map((tab, i) => {
          const selected = tab.id === active.id
          return (
            <button
              key={tab.id}
              ref={(el) => {
                buttons.current[i] = el
              }}
              type="button"
              role="tab"
              id={`way-${tab.id}`}
              tabIndex={selected ? 0 : -1}
              aria-selected={selected}
              aria-controls={`way-panel-${tab.id}`}
              className={selected ? 'g-tab active' : 'g-tab'}
              onClick={() => choose(tab.id)}
              onKeyDown={(e) => onKeyDown(e, i)}
            >
              {tab.label}
            </button>
          )
        })}
      </div>
      <div className="g-tabpanel" role="tabpanel" id={`way-panel-${active.id}`} aria-labelledby={`way-${active.id}`}>
        {active.blocks.map((b, i) => render(b, `${active.id}-${i}`))}
      </div>
    </div>
  )
}

function Table({ head, rows }: { head: string[]; rows: string[][] }) {
  const wide = head.length > 2
  return (
    <div className="g-table-wrap">
      <table className={wide ? 'g-table wide' : 'g-table'}>
        <thead>
          <tr>
            {head.map((h, i) => (
              <th key={i} scope="col">
                <Rich text={h} />
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((row, r) => (
            <tr key={r}>
              {row.map((cell, c) =>
                c === 0 ? (
                  <th key={c} scope="row">
                    <Rich text={cell} />
                  </th>
                ) : (
                  <td key={c} data-label={wide ? head[c]?.replaceAll('`', '') || undefined : undefined}>
                    <Rich text={cell} />
                  </td>
                ),
              )}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

function Blocks({ blocks, onCopied }: { blocks: Block[]; onCopied: (ok: boolean) => void }) {
  const origin = useOrigin() || 'https://bridge.example.com'
  const web = useSummary().data?.web
  const command = (text: string) => text.replace('{install}', installCommand(origin)).replace('{login}', loginCommand(origin))

  const render = (b: Block, key: string): ReactNode => {
    switch (b.kind) {
      case 'p':
        return (
          <p key={key}>
            <Rich text={b.text} />
          </p>
        )
      case 'h':
        return <h3 key={key}>{b.text}</h3>
      case 'cmd':
        return (
          <CopyCommand
            key={key}
            text={command(b.text)}
            label={b.label}
            kind={b.config ? 'config' : 'shell'}
            onCopied={onCopied}
          />
        )
      case 'list':
        return (
          <ul key={key} className="g-list">
            {b.items.map((item, i) => (
              <li key={i}>
                <Rich text={item} />
              </li>
            ))}
          </ul>
        )
      case 'table':
        return <Table key={key} head={b.head} rows={b.rows} />
      case 'cmds':
        return (
          <ul key={key} className="g-cmds">
            {b.items.map((item) => (
              <li key={item.command}>
                <div className="g-cmds-what">
                  <b>{item.what}</b>
                  {item.note && (
                    <span>
                      <Rich text={item.note} />
                    </span>
                  )}
                </div>
                <CopyCommand text={item.command} label={item.what} onCopied={onCopied} />
              </li>
            ))}
          </ul>
        )
      case 'note':
      case 'noweb':
        if (b.kind === 'noweb' && web !== false) return null
        return (
          <div key={key} className={b.kind === 'noweb' || b.tone === 'warn' ? 'note warn g-note' : 'note g-note'}>
            <AlertIcon className="icon-sm" />
            <div>
              <b>{b.title}</b>
              <span>
                <Rich text={b.text} />
              </span>
            </div>
          </div>
        )
      case 'tabs':
        return <Tabs key={key} label={b.label} tabs={b.tabs} render={render} />
      case 'links':
        return (
          <ul key={key} className="g-links">
            {b.items.map((item) => (
              <li key={item.href}>
                {leaves(item.href) ? (
                  <a href={item.href} target="_blank" rel="noopener noreferrer">
                    <span>{item.label}</span>
                    <ExternalIcon className="icon-xs" />
                  </a>
                ) : (
                  <a href={item.href}>
                    <span>{item.label}</span>
                    <ArrowRightIcon className="icon-xs" />
                  </a>
                )}
                <small>{item.note}</small>
              </li>
            ))}
          </ul>
        )
    }
  }
  return blocks.map((b, i) => render(b, String(i)))
}

function useReading(ids: string[]): { at: string; pct: number } {
  const [state, setState] = useState({ at: ids[0] ?? '', pct: 0 })
  const key = ids.join(' ')
  useEffect(() => {
    const list = key.split(' ')
    let asked = 0
    const look = () => {
      asked = 0
      const line = Math.max(140, innerHeight * 0.3)
      let now = list[0] ?? ''
      for (const id of list) {
        const el = document.getElementById(id)
        if (el && el.getBoundingClientRect().top <= line) now = id
      }
      const total = Math.max(1, document.documentElement.scrollHeight - innerHeight)
      const pct = Math.min(100, Math.max(0, Math.round((scrollY / total) * 100)))
      if (innerHeight + scrollY >= document.documentElement.scrollHeight - 4) now = list[list.length - 1] ?? now
      setState({ at: now, pct })
    }
    const onScroll = () => {
      if (!asked) asked = requestAnimationFrame(look)
    }
    look()
    addEventListener('scroll', onScroll, { passive: true })
    addEventListener('resize', onScroll)
    return () => {
      removeEventListener('scroll', onScroll)
      removeEventListener('resize', onScroll)
      cancelAnimationFrame(asked)
    }
  }, [key])
  return state
}

interface PartProps {
  section: Section
  number: number
  ends: boolean
  onCopied: (ok: boolean) => void
}

function Part({ section, number, ends, onCopied }: PartProps) {
  const kind = section.plain ? 'g-sec plain-sec' : ends ? 'g-sec ends' : 'g-sec'
  return (
    <section id={section.id} className={kind} aria-labelledby={`h-${section.id}`}>
      <div className="g-rail" aria-hidden="true">
        {!section.plain && <span className="g-num">{number}</span>}
      </div>
      <div className="g-content">
        <h2 id={`h-${section.id}`}>{section.title}</h2>
        {section.lead && (
          <p className="g-lead">
            <Rich text={section.lead} />
          </p>
        )}
        <Blocks blocks={section.blocks} onCopied={onCopied} />
      </div>
    </section>
  )
}

export function GuidePage() {
  const { locale, t } = useMessages(GUIDE_MESSAGES)
  const { t: shared } = useSharedI18n()
  const [said, say] = useState('')
  const [query, setQuery] = useState('')
  const { at: reading, pct } = useReading(t.sections.map((s) => s.id))
  useLanding()
  const onCopied = (ok: boolean) => say(ok ? shared.common.copiedCmdStatus : shared.common.selectedCmdStatus)

  useTitle(t.docTitle)

  const indexed = useMemo(() => t.sections.map((s, idx) => ({ section: s, num: idx + 1, hay: sectionSearchText(s) })), [t.sections])
  const q = query.trim().toLowerCase()
  const matches = useMemo(() => (q ? indexed.filter((x) => q.split(/\s+/).every((term) => x.hay.includes(term))) : indexed), [indexed, q])

  return (
    <>
      <a className="skip" href="#main">
        {shared.common.skipToMain}
      </a>
      <header>
        <div className="wrap bar">
          <Brand />
          <nav className="home-nav" aria-label={t.navAria}>
            <a href="/">{t.navHome}</a>
            <a href="/guide" aria-current="page">
              {t.navGuide}
            </a>
          </nav>
          <div className="bar-tools">
            <LangToggle />
            <ThemeToggle />
            <HeaderEnter />
          </div>
        </div>
        <progress className="g-progress" value={pct} max={100} aria-hidden="true" />
      </header>
      <main id="main" tabIndex={-1}>
        <div className="g-hero">
          <div className="wrap">
            <p className="g-eyebrow">{t.eyebrow}</p>
            <h1>{t.title}</h1>
            <p className="g-hero-lead">{t.lead}</p>
            <div className="g-search-bar">
              <SearchIcon className="icon-sm" />
              <input
                type="search"
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder={locale === 'en' ? 'Search steps & commands (e.g. ssh, windows, direct, uninstall)…' : '快速筛选章节或命令（如 ssh、windows、直连、更新、卸载）…'}
                aria-label={locale === 'en' ? 'Filter guide sections' : '筛选使用方法章节'}
              />
              {query && (
                <button type="button" className="ghost icon" aria-label={shared.common.clear} onClick={() => setQuery('')}>
                  <XIcon className="icon-xs" />
                </button>
              )}
            </div>
          </div>
        </div>
        <div className="wrap g-layout">
          <nav className="g-toc" aria-label={t.tocLabel}>
            <p className="g-toc-title">{t.tocLabel}</p>
            <ol>
              {matches.map(({ section: s, num }) => (
                <li key={s.id}>
                  <a href={'#' + s.id} aria-current={reading === s.id ? 'true' : undefined}>
                    <span className="g-toc-num" aria-hidden="true">
                      {s.plain ? '' : num}
                    </span>
                    <span>{s.short ?? s.title}</span>
                  </a>
                </li>
              ))}
            </ol>
          </nav>
          <div className="g-body">
            {matches.length ? (
              matches.map(({ section: s, num }, i) => (
                <Part
                  key={s.id}
                  section={s}
                  number={num}
                  ends={!matches[i + 1] || !!matches[i + 1]?.section.plain}
                  onCopied={onCopied}
                />
              ))
            ) : (
              <div className="card g-empty">
                <p>{locale === 'en' ? 'No section matches that keyword.' : '没有找到包含这个关键词的章节。'}</p>
                <button type="button" onClick={() => setQuery('')}>
                  {shared.common.clear}
                </button>
              </div>
            )}
          </div>
        </div>
        <p className="sr" role="status">
          {said}
        </p>
      </main>
      <Footer>
        <span>{shared.brand.full}</span>
        <a href="/">{t.footerHome}</a>
        <a href="/setup.md">{shared.common.docsLink}</a>
        <Source />
      </Footer>
    </>
  )
}
