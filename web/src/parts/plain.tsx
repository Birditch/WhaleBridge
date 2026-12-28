'use client'
import { useSharedI18n } from '@/i18n/use-i18n'
import { useTitle } from '@/lib/browser'
import { Brand } from './brand'
import { Footer } from './footer'
import { AlertIcon, ArrowRightIcon } from './icons'
import { LangToggle, ThemeToggle } from './theme'

/** A page that only says something: not found, or broken. */
export function Plain({ title, code, children }: { title: string; code?: string; children: React.ReactNode }) {
  const { t } = useSharedI18n()
  return (
    <>
      <header>
        <div className="wrap bar">
          <Brand />
          <div className="bar-tools">
            <LangToggle />
            <ThemeToggle />
          </div>
        </div>
      </header>
      <main id="main" className="wrap plain">
        <div className="card plain-card">
          <div className="plain-badge">
            <AlertIcon className="icon-md" />
            {code && <span className="mono">{code}</span>}
          </div>
          <h1>{title}</h1>
          {children}
        </div>
      </main>
      <Footer>
        <span>{t.brand.full}</span>
        <a href="/guide">{t.common.guideLink}</a>
        <a href="/setup.md">{t.common.docsLink}</a>
      </Footer>
    </>
  )
}

export function NotFoundView() {
  const { t } = useSharedI18n()
  useTitle(t.plain.notFoundTitle + t.brand.pageSuffix)

  return (
    <Plain title={t.plain.notFoundTitle} code="404">
      <p>{t.plain.notFoundBody}</p>
      <p className="acts">
        <a className="btn primary" href="/app">
          <span>{t.plain.openConsole}</span>
          <ArrowRightIcon className="icon-sm" />
        </a>
        <a className="btn" href="/">
          {t.plain.backHome}
        </a>
      </p>
    </Plain>
  )
}
