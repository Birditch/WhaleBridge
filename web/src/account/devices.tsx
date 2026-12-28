'use client'
import { useMemo, useState, type ReactNode } from 'react'
import { ACCOUNT_MESSAGES } from '@/i18n/account'
import { INSIGHT_MESSAGES } from '@/i18n/insight'
import { useMessages, useSharedI18n } from '@/i18n/use-i18n'
import { now } from '@/lib/api'
import { byPresence, troubles } from '@/lib/attention'
import { useOrigin } from '@/lib/browser'
import { ADD, installCommand, loginCommand } from '@/lib/commands'
import { ms, num, size, time } from '@/lib/format'
import { expiry, modeOf, presence, protoOf, reach, verdict } from '@/lib/meaning'
import { DEVICE_TABS, toDevice, toService, type DeviceTab } from '@/lib/routes'
import { ref, web } from '@/lib/safe'
import { lately } from '@/lib/traffic'
import type { Device, Happening, Service } from '@/lib/types'
import { Events, Machine, Seen } from '@/hub/machine'
import { Act, Back, Blank, Command, Fact, On, Pending, Stale, Stat, Stats, Table, Tabs, Title } from '@/hub/pieces'
import { copy, DEVICES, eventsOf, TRAFFIC, useDevices, useMe, useSlot } from '@/hub/store'
import { Glance } from '@/hub/traffic'
import { CommandBuilder } from '@/parts/builder'
import {
  ActivityIcon,
  AlertIcon,
  ChevronDownIcon,
  ChevronRightIcon,
  CopyIcon,
  EditIcon,
  LayersIcon,
  PlusIcon,
  SearchIcon,
  ServerIcon,
} from '@/parts/icons'
import { pause, probe, removeDevice, removeService, renameDevice, resume, revokeDevice } from './actions'

export function Home() {
  const { t } = useMessages(ACCOUNT_MESSAGES)
  return <Back href="#/">{t.backToDevices}</Back>
}

export function Missing({ what }: { what: string }) {
  const { t } = useMessages(ACCOUNT_MESSAGES)
  return (
    <Blank title={t.missingTitle(what)} text={t.missingBody}>
      <a className="btn" href="#/">
        {t.missingBtn}
      </a>
    </Blank>
  )
}

function More() {
  const { t } = useMessages(ACCOUNT_MESSAGES)
  return <a href="#/billing">{t.usageMore}</a>
}

export function Traffic({ short }: { short?: boolean }) {
  const { t } = useMessages(ACCOUNT_MESSAGES)
  const { usage: u, limits } = useMe()
  const q = limits.quota
  return (
    <>
      {q ? `${size(u.bytes)} / ${size(q)}` : size(u.bytes)}
      {q > 0 && (
        <meter
          min={0}
          max={q}
          low={q * 0.8}
          high={q * 0.95}
          optimum={0}
          value={Math.min(u.bytes, q)}
          aria-label={t.usageQuotaAria}
        />
      )}
      {!short && <small>{q ? t.usageQuotaHint : t.usageUnlimitedHint}</small>}
      {u.spare > 0 && <small>{t.usageSpare(size(u.spare))}</small>}
    </>
  )
}

export function Spent({ children }: { children: ReactNode }) {
  const { t } = useMessages(ACCOUNT_MESSAGES)
  const { limits, usage } = useMe()
  if (!limits.quota || usage.bytes < limits.quota) return null
  const on = usage.spare > 0
  return (
    <div className={on ? 'note' : 'note err'}>
      <b>{on ? t.quotaOnPacksTitle : t.quotaExhaustedTitle}</b>
      {on ? t.quotaOnPacksBody(size(usage.spare)) : t.quotaExhaustedBody}
      {children && <p>{children}</p>}
    </div>
  )
}

function Where({ s }: { s: Service }) {
  const { t } = useMessages(ACCOUNT_MESSAGES)
  const open = web(s.address)
  if (open)
    return (
      <span className="addr">
        <a href={open} target="_blank" rel="noopener noreferrer" title={open}>
          {open.replace(/^https?:\/\//, '')}
        </a>
        <button type="button" className="ghost icon" aria-label={t.copyAddressAria(s.name)} onClick={() => copy(open, t.addressCopied)}>
          <CopyIcon className="icon-xs" />
        </button>
      </span>
    )
  const secret = s.address
  if (secret)
    return (
      <button type="button" className="link" aria-label={t.copyAddressAria(s.name)} onClick={() => copy(secret, t.copySecretToast)}>
        <CopyIcon className="icon-xs" />
        {t.copyAddress}
      </button>
    )
  const command = 'whale connect ' + ref(s)
  return (
    <button
      type="button"
      className="link"
      title={command}
      aria-label={t.copyConnectAria(s.name)}
      onClick={() => copy(command, t.copyConnectToast)}
    >
      <CopyIcon className="icon-xs" />
      {t.copyConnect}
    </button>
  )
}

function RowActs({ s }: { s: Service }) {
  const { t } = useMessages(ACCOUNT_MESSAGES)
  const { t: shared } = useSharedI18n()
  return (
    <div className="acts tight">
      <Act className="sm" aria-label={t.svcProbeAria(s.name)} run={() => probe(s)}>
        {t.svcProbeShort}
      </Act>
      {s.paused ? (
        <Act className="sm primary" aria-label={t.svcResumeAria(s.name)} run={() => resume(s)}>
          {t.svcResumeShort}
        </Act>
      ) : (
        <button type="button" className="sm" aria-label={t.svcPauseAria(s.name)} onClick={() => pause(s)}>
          {shared.common.pause}
        </button>
      )}
      <button type="button" className="sm risky" aria-label={t.svcDeleteAria(s.name)} onClick={() => removeService(s)}>
        {t.svcDeleteShort}
      </button>
    </div>
  )
}

function Services({ of, showDevice = false }: { of: Service[]; showDevice?: boolean }) {
  const { locale, t } = useMessages(ACCOUNT_MESSAGES)
  const devices = useDevices()
  const signin = loginCommand(useOrigin())
  return (
    <Table
      name="svc"
      heads={[t.svcColName, t.svcColState, t.svcColWho, t.svcColAddress, t.svcColTraffic, t.svcColActions]}
      num={4}
      rows={of.map((s) => {
        const v = verdict(s, signin, locale)
        const [mode, who] = modeOf(s.mode, locale)
        return {
          key: s.id,
          cells: [
            <>
              <a href={toService(s.id)}>{s.name}</a>
              <small>
                {showDevice && (
                  <>
                    <a href={toDevice(s.device.id)}>{s.device.name}</a>
                    {' · '}
                  </>
                )}
                {protoOf(s.proto)}
              </small>
            </>,
            <On key="on" tone={v.tone}>
              {v.label}
            </On>,
            <>
              {mode}
              <small>{s.mode === 'private' ? reach(s, devices, locale) : who}</small>
            </>,
            <Where key="where" s={s} />,
            <>
              {size(s.traffic.up + s.traffic.down)}
              <small>
                {t.svcStreamsCount(num(s.traffic.streams, locale)) +
                  (Number(s.direct) > 0 ? t.svcDirectCount(num(Number(s.direct), locale)) : '')}
              </small>
            </>,
            <RowActs key="acts" s={s} />,
          ],
        }
      })}
    />
  )
}

function Adding({ d }: { d: Device }) {
  const { t } = useMessages(ACCOUNT_MESSAGES)
  const me = useMe()
  return (
    <details>
      <summary>{t.addServiceSummary}</summary>
      <p>{t.addServiceIntro(d.name)}</p>
      <CommandBuilder deviceName={d.name} webAvailable={!!me.tunnel} compact />
      <p>
        {t.addServiceFooterBefore}
        <code>whale service templates</code>
        {t.addServiceFooterAfter} <a href="/#scenarios">{t.addServiceScenariosLink}</a>
      </p>
    </details>
  )
}

function Offered({ d }: { d: Device }) {
  const { t } = useMessages(ACCOUNT_MESSAGES)
  return (
    <>
      {d.services.length ? <Services of={d.services} /> : <p className="none dim">{t.noServicesYet}</p>}
      {!d.vacant && <Adding d={d} />}
    </>
  )
}

function DeviceCard({ d, collapsed, onToggle }: { d: Device; collapsed: boolean; onToggle: () => void }) {
  const { locale, t } = useMessages(ACCOUNT_MESSAGES)
  const { t: shared } = useSharedI18n()
  const p = presence(d, now(), locale)
  const ready = d.services.filter((s) => s.state === 'ready').length
  const bytes = d.services.reduce((n, s) => n + s.traffic.up + s.traffic.down, 0)
  return (
    <section className="card dev">
      <div className="top">
        <button
          type="button"
          className="ghost dev-toggle"
          aria-expanded={!collapsed}
          aria-label={collapsed ? t.expandDeviceAria(d.name) : t.collapseDeviceAria(d.name)}
          onClick={onToggle}
        >
          {collapsed ? <ChevronRightIcon className="icon-sm" /> : <ChevronDownIcon className="icon-sm" />}
        </button>
        <h2>
          <a href={toDevice(d.id)}>{d.name}</a>
        </h2>
        <On tone={p.tone}>{p.label}</On>
        <div className="dev-pills">
          {d.online && d.rttMs != null && <span className="pill acc mono">{ms(d.rttMs, locale)}</span>}
          {d.services.length > 0 && (
            <span className={ready === d.services.length ? 'pill ok' : 'pill'}>
              {ready}/{d.services.length}
            </span>
          )}
          {bytes > 0 && <span className="pill">{size(bytes)}</span>}
          <small>{[p.more, d.platform, d.version && 'whale ' + d.version].filter(Boolean).join(' · ')}</small>
        </div>
        <a className="btn sm" href={toDevice(d.id)} aria-label={t.manageDeviceAria(d.name)}>
          {shared.common.manage}
        </a>
      </div>
      {!collapsed && <Offered d={d} />}
    </section>
  )
}

function Steps() {
  const { t } = useMessages(ACCOUNT_MESSAGES)
  const origin = useOrigin()
  const { relay } = useMe()
  return (
    <ol className="steps">
      <li>
        <h3>{t.stepInstallTitle}</h3>
        <p>{t.stepInstallBody}</p>
        <Command text={installCommand(origin)} />
        <p>
          {t.stepInstallWinBefore}
          <a href="/dl/whalebridge-windows-amd64.exe">amd64</a>
          {t.stepInstallWinOr}
          <a href="/dl/whalebridge-windows-arm64.exe">arm64</a>
          {t.stepInstallWinAfter}
        </p>
      </li>
      <li>
        <h3>{t.stepLoginTitle}</h3>
        <p>{t.stepLoginBody}</p>
        <Command text={loginCommand(origin)} />
        <p>{t.stepLoginRelay(relay)}</p>
      </li>
      <li>
        <h3>{t.stepExposeTitle}</h3>
        <p>{t.stepExposeBody}</p>
        {ADD.map((c) => (
          <Command key={c} text={c} />
        ))}
        <p>
          {t.stepExposeCombinedBefore}
          <code>whale up orca</code>
          {t.stepExposeCombinedAfter}
          <code>whale up web 3000</code> · <a href="/#scenarios">{t.addServiceScenariosLink}</a>
        </p>
      </li>
    </ol>
  )
}

const SHOWN = 4
type Show = 'all' | 'online' | 'offline' | 'trouble'
type ViewMode = 'devices' | 'services'

export function ListView() {
  const { locale, t } = useMessages(ACCOUNT_MESSAGES)
  const { data } = useSlot(DEVICES)
  const devices = useDevices()
  const { usage, limits } = useMe()
  const signin = loginCommand(useOrigin())
  const [query, setQuery] = useState('')
  const [show, setShow] = useState<Show>('all')
  const [viewMode, setViewMode] = useState<ViewMode>('devices')
  const [adding, setAdding] = useState(false)
  const [folded, setFolded] = useState<Record<string, boolean>>({})
  const sorted = useMemo(() => [...devices].sort(byPresence), [devices])

  if (!data)
    return (
      <div>
        <Title>{t.titles.list}</Title>
        <Pending path={DEVICES} />
      </div>
    )
  if (!devices.length)
    return (
      <div>
        <Title>{t.titles.list}</Title>
        <Stale paths={[DEVICES]} />
        <div className="card pad">
          <h2>{t.addFirstDeviceTitle}</h2>
          <p>{t.addFirstDeviceLead}</p>
          <Steps />
        </div>
      </div>
    )

  const wrong = troubles(sorted, signin, now(), locale)
  const bad = new Set(wrong.map((w) => w.device))
  const services = sorted.flatMap((d) => d.services)
  const ready = services.filter((s) => verdict(s, signin, locale).tone === 'ok').length
  const online = devices.filter((d) => d.online).length
  const offline = devices.filter((d) => !d.online).length
  const q = query.trim().toLowerCase()

  const shown = sorted.flatMap((d) => {
    if (show === 'online' && !d.online) return []
    if (show === 'offline' && d.online) return []
    if (show === 'trouble' && !bad.has(d.id)) return []
    if (!q || d.name.toLowerCase().includes(q)) return [d]
    const named = d.services.filter((s) => s.name.toLowerCase().includes(q))
    return named.length ? [{ ...d, services: named }] : []
  })

  const shownServices = shown
    .flatMap((d) => d.services)
    .filter((s) => {
      if (show === 'trouble') {
        const tone = verdict(s, signin, locale).tone
        return tone === 'err' || tone === 'warn'
      }
      return true
    })

  const filters: [Show, string, number][] = [
    ['all', t.homeFilterAll, devices.length],
    ['online', t.homeFilterOnline, online],
    ['offline', t.homeFilterOffline, offline],
    ['trouble', t.homeFilterTrouble, bad.size],
  ]

  return (
    <div>
      <Title
        acts={
          <button type="button" className={adding ? undefined : 'primary'} aria-expanded={adding} onClick={() => setAdding(!adding)}>
            <PlusIcon className="icon-sm" />
            <span>{adding ? t.homeAddDeviceClose : t.homeAddDevice}</span>
          </button>
        }
      >
        {t.titles.list}
      </Title>
      <Stale paths={[DEVICES]} />
      <Spent>
        <More />
      </Spent>
      {adding && (
        <div className="card pad adding">
          <h2>{t.addAnotherDevice}</h2>
          <Steps />
        </div>
      )}
      <Stats>
        <Stat k={t.usageDevices} more={t.statDevicesSub(num(devices.length, locale), num(limits.devices, locale))}>
          {t.statOnline(num(online, locale))}
        </Stat>
        <Stat k={t.usageServices} more={t.statServicesSub(num(services.length, locale))}>
          {t.statReady(num(ready, locale))}
        </Stat>
        <Stat k={t.usageTraffic(usage.period)} href="#/billing" more={<More />}>
          <Traffic short />
        </Stat>
        <Stat
          k={t.statAttention}
          tone={wrong.some((w) => w.tone === 'err') ? 'err' : wrong.length ? 'warn' : 'ok'}
          more={wrong.length ? t.statAttentionSub : t.statAttentionNoneSub}
        >
          {wrong.length ? t.statAttentionCount(num(wrong.length, locale)) : t.statAttentionNone}
        </Stat>
      </Stats>
      {wrong.length > 0 && (
        <section className="card attn" aria-label={t.attentionTitle}>
          <h2>
            <AlertIcon />
            {t.attentionTitle}
          </h2>
          <ul>
            {wrong.slice(0, SHOWN).map((w) => (
              <li key={w.key}>
                <a href={w.href}>{w.where}</a>
                <On tone={w.tone}>{w.what}</On>
              </li>
            ))}
          </ul>
          {wrong.length > SHOWN && <p className="dim">{t.attentionMore(num(wrong.length - SHOWN, locale))}</p>}
        </section>
      )}
      <div className="toolbar">
        <label className="search">
          <SearchIcon />
          <input
            type="search"
            name="q"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder={t.homeSearch}
            aria-label={t.homeSearch}
          />
        </label>
        <div className="tools">
          <div className="filter-pills" role="group" aria-label={t.homeFilterAria}>
            {filters.map(([id, label, n]) => (
              <button key={id} type="button" className="filter-pill" aria-pressed={show === id} onClick={() => setShow(id)}>
                {label}
                <span className="count">{num(n, locale)}</span>
              </button>
            ))}
          </div>
          <div className="seg-switch" role="group" aria-label={t.titles.list}>
            <button type="button" aria-pressed={viewMode === 'devices'} onClick={() => setViewMode('devices')}>
              <ServerIcon className="icon-xs" />
              <span>{t.viewByDevice}</span>
            </button>
            <button type="button" aria-pressed={viewMode === 'services'} onClick={() => setViewMode('services')}>
              <LayersIcon className="icon-xs" />
              <span>{t.viewAllServices}</span>
            </button>
          </div>
        </div>
      </div>

      {viewMode === 'services' ? (
        shownServices.length ? (
          <div className="card">
            <Services of={shownServices} showDevice />
          </div>
        ) : (
          <div className="card pad none-found">
            <p className="dim">{t.homeNoMatch}</p>
            <button
              type="button"
              onClick={() => {
                setQuery('')
                setShow('all')
              }}
            >
              {t.homeClear}
            </button>
          </div>
        )
      ) : shown.length ? (
        shown.map((d) => (
          <DeviceCard
            key={d.id}
            d={d}
            collapsed={!!folded[d.id]}
            onToggle={() => setFolded((f) => ({ ...f, [d.id]: !f[d.id] }))}
          />
        ))
      ) : (
        <div className="card pad none-found">
          <p className="dim">{t.homeNoMatch}</p>
          <button
            type="button"
            onClick={() => {
              setQuery('')
              setShow('all')
            }}
          >
            {t.homeClear}
          </button>
        </div>
      )}
    </div>
  )
}

function Gone({ id, depth, deepen }: { id: string; depth: number; deepen: (depth: number) => void }) {
  const { t } = useMessages(ACCOUNT_MESSAGES)
  const { t: insight } = useMessages(INSIGHT_MESSAGES)
  const path = eventsOf(id)
  const events = useSlot<{ events: Happening[] }>(path + depth)
  if (events.missing) return <Missing what={t.missingDeviceWord} />
  if (!events.data) return <Pending path={path + depth} />
  const name = events.data.events.find((e) => e.device)?.device?.name
  return (
    <>
      <Title sub={insight.removedBody}>{name ? insight.removedNamed(name) : insight.removedTitle}</Title>
      <Glance base={TRAFFIC} look={lately(id, true)} />
      <Events path={path} depth={depth} deepen={deepen} />
    </>
  )
}

export function DeviceView({ id, tab, depth, deepen }: { id: string; tab: DeviceTab; depth: number; deepen: (depth: number) => void }) {
  const { locale, t } = useMessages(ACCOUNT_MESSAGES)
  const { t: shared } = useSharedI18n()
  const { data } = useSlot(DEVICES)
  const d = useDevices().find((d) => d.id === id)
  const signin = loginCommand(useOrigin())
  if (!d)
    return (
      <div>
        <Home />
        {data ? <Gone id={id} depth={depth} deepen={deepen} /> : <Pending path={DEVICES} />}
      </div>
    )
  const p = presence(d, now(), locale)
  const end = expiry(d, now(), locale)
  return (
    <div>
      <Home />
      <Title
        sub={
          <>
            <On tone={p.tone}>{p.label}</On>
            <span className="meta">{[p.more, d.platform, d.version && 'whale ' + d.version].filter(Boolean).join(' · ')}</span>
          </>
        }
        acts={
          <button type="button" onClick={() => renameDevice(d)}>
            <EditIcon className="icon-xs" />
            <span>{shared.common.rename}</span>
          </button>
        }
      >
        {d.name}
      </Title>
      <Tabs
        label={t.devTabsAria}
        items={DEVICE_TABS.map((k) => ({
          href: toDevice(id, k),
          text: t.devTabs[k],
          current: k === tab,
          count: k === 'overview' ? d.services.length : undefined,
        }))}
      />
      <Stale paths={[DEVICES]} />
      <Spent>
        <More />
      </Spent>
      {d.vacant && (
        <div className="note warn">
          <b>{t.vacantBannerTitle}</b>
          {t.vacantBannerBody}
          <Command text={signin} />
        </div>
      )}
      {tab === 'overview' && (
        <>
          <Stats>
            <Stat k={t.factState} more={p.more}>
              {p.label}
            </Stat>
            <Stat k={t.factRtt}>{d.rttMs == null ? shared.common.noData : ms(d.rttMs, locale)}</Stat>
            <Stat k={t.factJoined}>{time(d.created)}</Stat>
            <Stat k={t.factCertExpiry} more={end.more} tone={end.tone}>
              {end.value}
            </Stat>
          </Stats>
          <section className="sect">
            <h2>{t.sectionServices}</h2>
            <div className="card dev">
              <Offered d={d} />
            </div>
          </section>
          <Glance base={TRAFFIC} look={lately(id, false)} />
        </>
      )}
      {tab === 'machine' && (
        <>
          <section className="sect">
            <h2>{t.sectionIdentity}</h2>
            <div className="card pad">
              <dl className="kv">
                {!d.facts && (
                  <>
                    <Fact k={t.factSystem}>{d.platform || shared.common.notReported}</Fact>
                    <Fact k={t.factVersion}>{d.version || shared.common.notReported}</Fact>
                  </>
                )}
                <Seen of={d} />
                <Fact k={t.factDeviceId}>
                  <code>{d.id}</code>
                </Fact>
              </dl>
            </div>
          </section>
          <Machine of={d} />
        </>
      )}
      {tab === 'events' && <Events path={eventsOf(id)} depth={depth} deepen={deepen} />}
      {tab === 'settings' && (
        <>
          <section className="sect">
            <h2>{t.devTabs.settings}</h2>
            <div className="card rows">
              <div className="line">
                <div>
                  <h3>{t.settingsRenameTitle}</h3>
                  <p>{t.settingsRenameDesc}</p>
                </div>
                <button type="button" onClick={() => renameDevice(d)}>
                  {shared.common.rename}
                </button>
              </div>
            </div>
          </section>
          <section className="sect">
            <h2>{t.sectionDisableDevice}</h2>
            <div className="card rows">
              {!d.vacant && (
                <div className="line">
                  <div>
                    <h3>{t.revokeKeyTitle}</h3>
                    <p>{t.revokeKeyDesc}</p>
                  </div>
                  <button type="button" className="risky" onClick={() => revokeDevice(d)}>
                    {t.revokeKeyBtn}
                  </button>
                </div>
              )}
              <div className="line">
                <div>
                  <h3>{t.removeDeviceTitle}</h3>
                  <p>{t.removeDeviceDesc}</p>
                </div>
                <button type="button" className="risky" onClick={() => removeDevice(d)}>
                  {t.removeDeviceBtn}
                </button>
              </div>
            </div>
          </section>
        </>
      )}
    </div>
  )
}

export { ActivityIcon }
