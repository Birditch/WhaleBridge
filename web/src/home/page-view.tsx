'use client'
// Public landing page: usage scenarios, access modes, interactive command builder, security model, platforms.
// Deliberately exposes ZERO live server metrics, versions, uptime, or host information.
import { useEffect, useState } from 'react'
import { HOME_MESSAGES } from '@/i18n/home'
import { useMessages, useSharedI18n } from '@/i18n/use-i18n'
import { useLanding, useTitle } from '@/lib/browser'
import type { Mode } from '@/lib/types'
import { Brand } from '@/parts/brand'
import { CommandBuilder } from '@/parts/builder'
import { Footer } from '@/parts/footer'
import {
  ArrowRightIcon,
  EyeIcon,
  GlobeIcon,
  LaptopIcon,
  LinkIcon,
  LockIcon,
  RelayIcon,
  ServerIcon,
  ShieldIcon,
  UserCheckIcon,
  ZapIcon,
} from '@/parts/icons'
import { LangToggle, ThemeToggle } from '@/parts/theme'
import { KINDS_BY_LOCALE, MODES_BY_LOCALE, PLATFORMS_BY_LOCALE } from './content'
import { Enter, HeaderEnter, Invite, Notice, NoWeb, Source, Steps } from './live'
import { Scenarios } from './scenarios'
import { useSummary } from './summary'

const SECTIONS = ['scenarios', 'modes', 'start', 'trust', 'platforms'] as const

function useSectionSpy(): string {
  const [active, setActive] = useState('')
  useEffect(() => {
    let raf = 0
    const check = () => {
      raf = 0
      const line = Math.max(150, innerHeight * 0.28)
      let current = ''
      for (const id of SECTIONS) {
        const el = document.getElementById(id)
        if (el && el.getBoundingClientRect().top <= line) current = id
      }
      setActive(current)
    }
    const onScroll = () => {
      if (!raf) raf = requestAnimationFrame(check)
    }
    check()
    addEventListener('scroll', onScroll, { passive: true })
    addEventListener('resize', onScroll)
    return () => {
      removeEventListener('scroll', onScroll)
      removeEventListener('resize', onScroll)
      cancelAnimationFrame(raf)
    }
  }, [])
  return active
}

function ModeIcon({ mode }: { mode: Mode }) {
  switch (mode) {
    case 'private':
      return <LockIcon className="icon-md" />
    case 'login':
      return <UserCheckIcon className="icon-md" />
    case 'link':
      return <LinkIcon className="icon-md" />
    case 'public':
      return <GlobeIcon className="icon-md" />
  }
}

export function HomePage() {
  const { locale, t } = useMessages(HOME_MESSAGES)
  const { t: shared } = useSharedI18n()
  const summary = useSummary().data
  const activeSec = useSectionSpy()
  const modes = MODES_BY_LOCALE[locale]
  const kinds = KINDS_BY_LOCALE[locale]
  const platforms = PLATFORMS_BY_LOCALE[locale]
  const [g0, g1, [g2a, g2code, g2b], g3, g4] = t.trustGuaranteeItems
  useLanding()

  useTitle(t.docTitle)

  const navItems: [id: string, label: string][] = [
    ['scenarios', t.navScenarios],
    ['modes', t.navModes],
    ['start', t.navStart],
    ['trust', t.navTrust],
    ['platforms', t.navPlatforms],
  ]

  return (
    <>
      <a className="skip" href="#main">
        {shared.common.skipToMain}
      </a>
      <header>
        <div className="wrap bar">
          <Brand />
          <nav className="home-nav" aria-label={t.navAria}>
            {navItems.map(([id, label]) => (
              <a key={id} href={`#${id}`} aria-current={activeSec === id ? 'true' : undefined}>
                {label}
              </a>
            ))}
            <a href="/guide">{t.navGuide}</a>
          </nav>
          <div className="bar-tools">
            <LangToggle />
            <ThemeToggle />
            <HeaderEnter />
          </div>
        </div>
      </header>
      <main id="main" tabIndex={-1}>
        <div className="hero">
          <div className="wrap">
            <Notice />
            <div className="hero-badge">
              <span className="live-dot" aria-hidden="true" />
              <span>{t.heroBadge}</span>
            </div>
            <h1>
              <span>{t.heroTitleA}</span>
              <span className="hero-accent">{t.heroTitleB}</span>
            </h1>
            <p className="lead">
              {t.heroLeadBefore}
              <code>whale</code>
              {t.heroLeadAfter}
            </p>
            <div className="acts">
              <Enter />
              <a className="btn" href="#scenarios">
                {t.viewScenarios}
              </a>
              <a className="btn ghost" href="#start">
                {t.viewInstall}
              </a>
            </div>
            <Invite />
            <div className="path-shell">
              <ol className="path" aria-label={t.pathAria}>
                <li className="node">
                  <span className="node-icon">
                    <LaptopIcon className="icon-md" />
                  </span>
                  <div>
                    <b>{t.pathVisitorTitle}</b>
                    <small>{t.pathVisitorSub}</small>
                  </div>
                </li>
                <li className="hop">{t.pathHopLeft}</li>
                <li className="node mid">
                  <span className="node-icon">
                    <RelayIcon className="icon-md" />
                  </span>
                  <div>
                    <b>{t.pathRelayTitle}</b>
                    <small>{t.pathRelaySub}</small>
                  </div>
                </li>
                <li className="hop">
                  {t.pathHopRightA}
                  <br />
                  {t.pathHopRightB}
                </li>
                <li className="node">
                  <span className="node-icon">
                    <ServerIcon className="icon-md" />
                  </span>
                  <div>
                    <b>{t.pathDeviceTitle}</b>
                    <small>{t.pathDeviceSub}</small>
                  </div>
                </li>
              </ol>
              <div className="path-direct">
                <span className="pill ok">
                  <ZapIcon className="icon-xs" />
                  <span>{t.pathDirectBadge}</span>
                </span>
                <small>{t.pathDirectDesc}</small>
              </div>
            </div>
          </div>
        </div>

        <div className="wrap">
          <section id="scenarios">
            <div className="sec-head">
              <h2>{t.scenariosHeading}</h2>
              <p className="lead">{t.scenariosLead}</p>
            </div>
            <Scenarios />
          </section>

          <section id="modes">
            <div className="sec-head">
              <h2>{t.modesHeading}</h2>
              <p className="lead">{t.modesLead}</p>
            </div>
            <div className="mode-grid">
              {modes.map((m) => (
                <article key={m.mode} className="card mode-card" data-m={m.mode}>
                  <div className="mode-top">
                    <span className="mode-icon">
                      <ModeIcon mode={m.mode} />
                    </span>
                    <span className="pill mono">{m.mode}</span>
                  </div>
                  <h3>{m.name}</h3>
                  <dl className="mode-specs">
                    <div>
                      <dt>{t.modesColWho}</dt>
                      <dd>{m.who}</dd>
                    </div>
                    <div>
                      <dt>{t.modesColServices}</dt>
                      <dd>{m.services}</dd>
                    </div>
                    <div>
                      <dt>{t.modesColNeeds}</dt>
                      <dd>{m.needs}</dd>
                    </div>
                    <div>
                      <dt>{t.modesColRelaySees}</dt>
                      <dd>{m.relaySees}</dd>
                    </div>
                  </dl>
                </article>
              ))}
            </div>
            <NoWeb />
          </section>

          <section id="start">
            <div className="sec-head">
              <h2>{t.startHeading}</h2>
              <p className="lead">{t.startLead}</p>
            </div>
            <Steps />
            <div className="home-builder">
              <CommandBuilder webAvailable={summary?.web !== false} />
            </div>
            <div className="card kinds">
              <h3>{t.kindsHeading}</h3>
              <dl>
                {kinds.map(([what, command]) => (
                  <div key={what}>
                    <dt>{what}</dt>
                    <dd>
                      <code>{command}</code>
                    </dd>
                  </div>
                ))}
              </dl>
              <p className="dim">
                {t.kindsFooterBefore}
                <code>whale service templates</code>
                {t.kindsFooterMiddle}
                <a href="/setup.md">{t.kindsFooterLink}</a>
                {t.kindsFooterAfter}
              </p>
            </div>
            <div className="card next-step">
              <div>
                <h3>{t.guideTitle}</h3>
                <p>{t.guideText}</p>
              </div>
              <a className="btn primary" href="/guide">
                <span>{t.guideLink}</span>
                <ArrowRightIcon className="icon-sm" />
              </a>
            </div>
          </section>

          <section id="trust">
            <div className="sec-head">
              <h2>{t.trustHeading}</h2>
              <p className="lead">{t.trustLead}</p>
            </div>
            <div className="two">
              <div className="card">
                <div className="trust-head">
                  <span className="trust-icon ok">
                    <ShieldIcon className="icon-md" />
                  </span>
                  <h3>{t.trustGuaranteeHeading}</h3>
                </div>
                <ul>
                  <li>{g0}</li>
                  <li>{g1}</li>
                  <li>
                    {g2a}
                    <code>{g2code}</code>
                    {g2b}
                  </li>
                  <li>{g3}</li>
                  <li>{g4}</li>
                </ul>
              </div>
              <div className="card">
                <div className="trust-head">
                  <span className="trust-icon info">
                    <EyeIcon className="icon-md" />
                  </span>
                  <h3>{t.trustRelayHeading}</h3>
                </div>
                <ul>
                  <li>
                    <b>{t.trustRelayItems.all[0]}</b>
                    {t.trustRelayItems.all[1]}
                  </li>
                  <li>
                    <b>{t.trustRelayItems.priv[0]}</b>
                    {t.trustRelayItems.priv[1]}
                  </li>
                  <li>
                    <b>{t.trustRelayItems.web[0]}</b>
                    {t.trustRelayItems.web[1]}
                  </li>
                  <li>
                    <b>{t.trustRelayItems.link[0]}</b>
                    {t.trustRelayItems.link[1]}
                  </li>
                  <li>
                    <b>{t.trustRelayItems.direct[0]}</b>
                    {t.trustRelayItems.direct[1]}
                  </li>
                  <li>{t.trustRelayItems.advice}</li>
                </ul>
              </div>
            </div>
          </section>

          <section id="platforms">
            <div className="sec-head">
              <h2>{t.platformsHeading}</h2>
              <p className="lead">{t.platformsLead}</p>
            </div>
            <div className="platform-grid">
              {platforms.map((p) => (
                <article key={p.system} className="card platform-card">
                  <div className="platform-top">
                    <h3>{p.system}</h3>
                    <span className={p.experimental ? 'pill warn' : 'pill acc'}>{p.badge}</span>
                  </div>
                  <dl className="platform-specs">
                    <div>
                      <dt>{t.platformsColInstall}</dt>
                      <dd>{p.install}</dd>
                    </div>
                    <div>
                      <dt>{t.platformsColBackground}</dt>
                      <dd>{p.background}</dd>
                    </div>
                  </dl>
                </article>
              ))}
            </div>
            <p className="dim" id="planned">
              <b>{t.platformsPlannedLead}</b>
              {t.platformsPlannedText}
            </p>
          </section>
        </div>
      </main>
      <Footer>
        <span>{shared.brand.full}</span>
        <a href="/guide">{shared.common.guideLink}</a>
        <a href="/setup.md">{shared.common.docsLink}</a>
        <Source />
      </Footer>
    </>
  )
}
