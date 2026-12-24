'use client'
// What surrounds a view of either console: the bar, the sign-in state, the dialog and the toast.
import { useEffect, useRef, type ReactNode } from 'react'
import { HubError, messageOf } from '@/lib/api'
import { reloadWhenRestored } from '@/lib/browser'
import { signin } from '@/lib/routes'
import { face } from '@/lib/safe'
import type { Me } from '@/lib/types'
import { Brand } from '@/parts/brand'
import { Footer } from '@/parts/footer'
import { Sheet, Toast } from './overlays'
import { Act, Blank } from './pieces'
import { call, dismiss, poll, run, start, toast, useHub } from './store'

interface Props {
  /** The address signing in comes back to. */
  here: string
  /** What the title of the page says once somebody is signed in. */
  title: (me: Me) => string
  /** What the current view reads. */
  needs: (me: Me) => string[]
  tabs: (me: Me) => { href: string; text: string; current: boolean }[]
  /** The view. Only asked for while somebody is signed in. */
  children: () => ReactNode
}

export function Frame({ here, title, needs, tabs, children }: Props) {
  const { me, out, error } = useHub()
  const main = useRef<HTMLElement>(null)
  const latest = useRef(needs)
  useEffect(() => {
    latest.current = needs
  })
  useEffect(() => run((me) => latest.current(me)), [])
  useEffect(() => reloadWhenRestored(), [])
  useEffect(() => {
    const moved = () => {
      if (location.hash === '#main') return
      dismiss()
      scrollTo(0, 0)
      main.current?.focus({ preventScroll: true })
    }
    addEventListener('hashchange', moved)
    return () => removeEventListener('hashchange', moved)
  }, [])
  // Reads at once what a view needs, when it opens and when it changes what it asks for.
  const wanted = me && here + ' ' + needs(me).join(' ')
  useEffect(() => {
    if (wanted) void poll()
  }, [wanted])
  const name = out ? '请先登录' : me ? title(me) : null
  useEffect(() => {
    if (name) document.title = name + ' · 鲸桥'
  }, [name])

  return (
    <>
      <a
        className="skip"
        href="#main"
        onClick={(e) => {
          e.preventDefault() // what follows the # is an address here
          main.current?.focus()
        }}
      >
        跳到主要内容
      </a>
      <header>
        <div className="wrap bar">
          <Brand />
          <nav aria-label="主导航" id="nav">
            {me &&
              tabs(me).map((t) => (
                <a
                  key={t.href}
                  href={t.href}
                  className={t.href.startsWith('/admin') ? 'op' : undefined}
                  aria-current={t.current ? 'page' : undefined}
                >
                  {t.text}
                </a>
              ))}
          </nav>
          <div className="me">{me && <Self me={me} />}</div>
        </div>
      </header>
      <main id="main" className="wrap" tabIndex={-1} ref={main}>
        {out ? (
          <div className="card blank">
            <h1>请先登录</h1>
            <p>你还没有登录，或者登录已经过期。</p>
            <a className="btn primary" href={signin(here)}>
              使用 GitHub 登录
            </a>
          </div>
        ) : me ? (
          children()
        ) : error ? (
          <div>
            <h1 className="sr">控制台</h1>
            <Blank title="暂时打不开控制台" text={error}>
              <button type="button" onClick={() => void start()}>
                重试
              </button>
            </Blank>
          </div>
        ) : (
          <>
            <p role="status">正在读取…</p>
            <noscript>
              <p>控制台需要启用 JavaScript。</p>
            </noscript>
          </>
        )}
      </main>
      <Footer>
        <span>鲸桥 WhaleBridge</span>
        <a href="/setup.md">命令与 API 说明</a>
      </Footer>
      <Sheet />
      <Toast />
    </>
  )
}

function Self({ me }: { me: Me }) {
  const src = face(me.avatar)
  return (
    <>
      {/* A small picture from GitHub: there is nothing here that could make it smaller. */}
      {/* eslint-disable-next-line @next/next/no-img-element */}
      {src && <img className="av" src={src} alt="" referrerPolicy="no-referrer" />}
      <span title={me.login}>{me.login}</span>
      <Act
        run={async () => {
          try {
            await call('POST', '/auth/logout', {})
            location.replace('/')
          } catch (e) {
            // Signed out already is no failure to sign out.
            if (!(e instanceof HubError && e.status === 401)) toast('没有退出：' + messageOf(e))
          }
        }}
      >
        退出
      </Act>
    </>
  )
}
