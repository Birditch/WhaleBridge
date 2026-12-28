'use client'
// The guide: how whale is used, one step after the other, every command ready to copy.
// What it says is in src/i18n/guide.ts; this file only lays it out.
import { useEffect, useRef, useState, useSyncExternalStore, type KeyboardEvent, type ReactNode } from 'react'
import { GUIDE_MESSAGES, type Block, type Section, type Tab, type TabId } from '@/i18n/guide'
import { useMessages, useSharedI18n } from '@/i18n/use-i18n'
import { HeaderEnter, Source } from '@/home/live'
import { useSummary } from '@/home/summary'
import { useLanding, useOrigin } from '@/lib/browser'
import { installCommand, loginCommand } from '@/lib/commands'
import { leaves, pieces } from '@/lib/rich'
import { Brand } from '@/parts/brand'
import { CopyCommand } from '@/parts/command'
import { Footer } from '@/parts/footer'
import { AlertIcon, ArrowRightIcon, ExternalIcon } from '@/parts/icons'
import { LangToggle, ThemeToggle } from '@/parts/theme'

/** Text with `code`, **bold** and [links](/app) in it. */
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
/** The way of installing this computer most likely wants, known only in the browser. */
const useLikely = (): TabId =>
  useSyncExternalStore<TabId>(never, () => (/Windows/i.test(navigator.userAgent) ? 'windows' : 'script'), () => 'script')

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
  // The first cell names its row. Read as a list on a narrow screen, every other cell of a
  // table with more than two columns says which column it is.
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
        // What a hub cannot do is only said where it is so, and only once that is known.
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

/** The section the reader is in: the last one whose heading has passed the top of the window. */
function useReading(ids: string[]): string {
  const [at, setAt] = useState(ids[0] ?? '')
  const key = ids.join(' ')
  useEffect(() => {
    const list = key.split(' ')
    let asked = 0
    const look = () => {
      asked = 0
      // A heading counts as reached a little before it gets to the top: by then it is what is being read.
      const line = Math.max(140, innerHeight * 0.3)
      let now = list[0] ?? ''
      for (const id of list) {
        const el = document.getElementById(id)
        if (el && el.getBoundingClientRect().top <= line) now = id
      }
      // At the very bottom the last section is the one being read, however short it is.
      if (innerHeight + scrollY >= document.documentElement.scrollHeight - 4) now = list[list.length - 1] ?? now
      setAt(now)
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
  return at
}

interface PartProps {
  section: Section
  number: number
  /** The last step: no line leads on from it. */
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
  const { t } = useMessages(GUIDE_MESSAGES)
  const { t: shared } = useSharedI18n()
  const [said, say] = useState('')
  const reading = useReading(t.sections.map((s) => s.id))
  useLanding()
  const onCopied = (ok: boolean) => say(ok ? shared.common.copiedCmdStatus : shared.common.selectedCmdStatus)

  useEffect(() => {
    document.title = t.docTitle
  }, [t.docTitle])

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
      </header>
      <main id="main" tabIndex={-1}>
        <div className="g-hero">
          <div className="wrap">
            <p className="g-eyebrow">{t.eyebrow}</p>
            <h1>{t.title}</h1>
            <p className="g-hero-lead">{t.lead}</p>
          </div>
        </div>
        <div className="wrap g-layout">
          <nav className="g-toc" aria-label={t.tocLabel}>
            <p className="g-toc-title">{t.tocLabel}</p>
            <ol>
              {t.sections.map((s, i) => (
                <li key={s.id}>
                  <a href={'#' + s.id} aria-current={reading === s.id ? 'true' : undefined}>
                    <span className="g-toc-num" aria-hidden="true">
                      {s.plain ? '' : i + 1}
                    </span>
                    <span>{s.short ?? s.title}</span>
                  </a>
                </li>
              ))}
            </ol>
          </nav>
          <div className="g-body">
            {t.sections.map((s, i) => (
              <Part key={s.id} section={s} number={i + 1} ends={!t.sections[i + 1] || !!t.sections[i + 1]?.plain} onCopied={onCopied} />
            ))}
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
