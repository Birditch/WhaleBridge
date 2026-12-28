'use client'
// Role-aware Liquid Glass layout shell for the personal console (/app) and operator console (/admin).
import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react'
import { useSharedI18n } from '@/i18n/use-i18n'
import { HubError, messageOf } from '@/lib/api'
import { reloadWhenRestored, useTitle } from '@/lib/browser'
import { clockTime } from '@/lib/format'
import { signin } from '@/lib/routes'
import { face } from '@/lib/safe'
import type { Me } from '@/lib/types'
import { Brand } from '@/parts/brand'
import { Footer } from '@/parts/footer'
import {
  ArrowRightIcon,
  BookIcon,
  GithubIcon,
  RefreshIcon,
  SearchIcon,
  ShieldIcon,
  SignOutIcon,
  TerminalIcon,
  UserIcon,
} from '@/parts/icons'
import { LangToggle, ThemeToggle } from '@/parts/theme'
import { Sheet, Toast } from './overlays'
import { Palette, usePaletteHotkey, type PaletteItem } from './palette'
import { Act, Blank, PendingSkeleton } from './pieces'
import { call, dismiss, poll, run, start, toast, useHub } from './store'

export interface SwitchLink {
  href: string
  text: string
  kind: 'admin' | 'account'
}

interface Props {
  /** Which permission surface this shell represents. */
  surface: 'account' | 'admin'
  /** Optional role badge displayed next to the brand (e.g. Hub Admin). */
  badge?: string
  /** Optional workspace switcher pill placed apart from primary navigation. */
  switchLink?: (me: Me) => SwitchLink | null
  /** The address signing in comes back to. */
  here: string
  /** What the title of the page says once somebody is signed in. */
  title: (me: Me) => string
  /** Localized fallback title before sign-in state resolves. */
  defaultTitle: string
  /** Localized navigation landmark label. */
  navLabel?: string
  /** What the current view reads. */
  needs: (me: Me) => string[]
  tabs: (me: Me) => { href: string; text: string; current: boolean; icon?: ReactNode }[]
  /** Optional Cmd+K command palette items scoped strictly to this console surface. */
  palette?: (me: Me) => PaletteItem[]
  /** What stands under the navigation where there is room for it: beside the page, on a wide screen. */
  aside?: (me: Me) => ReactNode
  /** The view. Only rendered while somebody is signed in. */
  children: () => ReactNode
}

export function Frame({
  surface,
  badge,
  switchLink,
  here,
  title,
  defaultTitle,
  navLabel,
  needs,
  tabs,
  palette,
  aside,
  children,
}: Props) {
  const { locale, t } = useSharedI18n()
  const { me, out, error, syncing, syncedAt } = useHub()
  const main = useRef<HTMLElement>(null)
  const latest = useRef(needs)
  const [paletteOpen, setPaletteOpen] = useState(false)

  useEffect(() => {
    latest.current = needs
  })
  useEffect(() => run((currentMe) => latest.current(currentMe)), [])
  useEffect(() => reloadWhenRestored(), [])
  useEffect(() => {
    const moved = () => {
      if (location.hash === '#main') return
      dismiss()
      setPaletteOpen(false)
      scrollTo(0, 0)
      main.current?.focus({ preventScroll: true })
    }
    addEventListener('hashchange', moved)
    return () => removeEventListener('hashchange', moved)
  }, [])

  const togglePalette = useCallback(() => {
    if (me && palette) setPaletteOpen((o) => !o)
  }, [me, palette])
  usePaletteHotkey(togglePalette)

  // Fetch only when the required API paths actually change (not on intra-view hash transitions).
  const wanted = me ? needs(me).join(' ') : ''
  useEffect(() => {
    if (wanted) void poll()
  }, [wanted])

  const docName = out ? t.frame.signInTitle : me ? title(me) : error ? t.frame.consoleUnavailable : defaultTitle
  useTitle(docName + t.brand.pageSuffix)

  const items = me ? tabs(me) : []
  const current = items.find((tab) => tab.current)?.href
  const nav = useRef<HTMLElement>(null)
  useEffect(() => {
    nav.current?.querySelector('[aria-current]')?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
  }, [current])
  const switcher = me && switchLink ? switchLink(me) : null
  const paletteItems = me && palette && paletteOpen ? palette(me) : []
  const syncLabel = syncing
    ? t.common.refreshing
    : syncedAt
      ? t.common.syncedAt(clockTime(syncedAt, locale))
      : t.common.syncedJustNow

  return (
    <div className={surface === 'admin' ? 'shell shell-admin' : 'shell'}>
      <a
        className="skip"
        href="#main"
        onClick={(e) => {
          e.preventDefault()
          main.current?.focus()
        }}
      >
        {t.common.skipToMain}
      </a>
      {/* Beside the page on a wide screen, above it on a narrow one. */}
      <header className="side">
        <Brand badge={badge} href={surface === 'admin' ? '/admin' : '/'} />
        {me && palette && (
          <button
            type="button"
            className="side-cmd"
            aria-label={t.palette.triggerAria}
            onClick={() => setPaletteOpen(true)}
          >
            <SearchIcon className="icon-xs" />
            <span>{t.palette.trigger}</span>
            <span className="kbd">⌘K</span>
          </button>
        )}
        {items.length > 0 && (
          <nav aria-label={navLabel ?? t.frame.navAria} id="nav" ref={nav}>
            {items.map((tab) => (
              <a key={tab.href} href={tab.href} aria-current={tab.current ? 'page' : undefined}>
                {tab.icon}
                <span>{tab.text}</span>
              </a>
            ))}
            {switcher && (
              <a href={switcher.href} className={switcher.kind === 'admin' ? 'nav-switch nav-switch-admin' : 'nav-switch'}>
                {switcher.kind === 'admin' ? <ShieldIcon /> : <UserIcon />}
                <span>{switcher.text}</span>
                <ArrowRightIcon className="go" />
              </a>
            )}
          </nav>
        )}
        {me && aside && <div className="side-more">{aside(me)}</div>}
        <div className="side-help">
          <a href="/guide">
            <BookIcon />
            <span>{t.common.guideLink}</span>
          </a>
          <a href="/setup.md">
            <TerminalIcon />
            <span>{t.common.docsLink}</span>
          </a>
        </div>
        <div className="side-foot">
          {me && (
            <div className="sync-bar">
              <span className="sync-dot" data-busy={syncing ? 'true' : undefined} aria-hidden="true" />
              <span className="sync-text">{syncLabel}</span>
              <button
                type="button"
                className="ghost icon"
                disabled={syncing}
                aria-label={t.common.refresh}
                title={t.common.refresh}
                onClick={() => void poll(true)}
              >
                <RefreshIcon className={syncing ? 'icon-xs spin' : 'icon-xs'} />
              </button>
            </div>
          )}
          <div className="bar-tools">
            <LangToggle />
            <ThemeToggle />
          </div>
          {me && (
            <div className="me">
              <Self me={me} page={surface === 'admin' ? '/app#/me' : '#/me'} />
            </div>
          )}
        </div>
      </header>
      <div className="page">
        <main id="main" className="wrap" tabIndex={-1} ref={main}>
          {out ? (
            <div className="card blank">
              <h1>{t.frame.signInTitle}</h1>
              <p>{t.frame.signInLead}</p>
              <a className="btn primary" href={signin(here)}>
                <GithubIcon className="icon-sm" />
                <span>{t.frame.signInBtn}</span>
              </a>
            </div>
          ) : me ? (
            children()
          ) : error ? (
            <div>
              <h1 className="sr">{defaultTitle}</h1>
              <Blank title={t.frame.consoleUnavailable} text={error}>
                <button type="button" className="primary" onClick={() => void start()}>
                  {t.common.retry}
                </button>
              </Blank>
            </div>
          ) : (
            <>
              <PendingSkeleton label={t.common.loading} />
              <noscript>
                <p>{t.frame.noscript}</p>
              </noscript>
            </>
          )}
        </main>
        <Footer>
          <span>{t.brand.full}</span>
          <a href="/guide">{t.common.guideLink}</a>
          <a href="/setup.md">{t.common.docsLink}</a>
          {/* On a narrow screen the row at the top has no room for it. */}
          <div className="foot-tools">
            <LangToggle />
          </div>
        </Footer>
      </div>
      <Sheet />
      {palette && <Palette open={paletteOpen} onClose={() => setPaletteOpen(false)} items={paletteItems} />}
      <Toast />
    </div>
  )
}

function Self({ me, page }: { me: Me; page: string }) {
  const { t } = useSharedI18n()
  const src = face(me.avatar)
  const initial = (me.login || me.name || '?').slice(0, 1).toUpperCase()
  return (
    <>
      <a className="me-chip" href={page} aria-label={t.frame.meAria(me.login)}>
        {/* eslint-disable-next-line @next/next/no-img-element */}
        {src ? <img className="av" src={src} alt="" referrerPolicy="no-referrer" /> : <span className="av av-mono" aria-hidden="true">{initial}</span>}
        <span className="me-login" title={me.login}>{me.login}</span>
      </a>
      <Act
        className="ghost out"
        aria-label={t.frame.signOut}
        title={t.frame.signOut}
        run={async () => {
          try {
            await call('POST', '/auth/logout', {})
            location.replace('/')
          } catch (e) {
            if (!(e instanceof HubError && e.status === 401)) toast(t.frame.signOutFailed(messageOf(e)))
          }
        }}
      >
        <SignOutIcon />
        <span>{t.frame.signOut}</span>
      </Act>
    </>
  )
}
