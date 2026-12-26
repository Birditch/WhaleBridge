'use client'
import type { ReactNode } from 'react'
import { ACCOUNT_MESSAGES } from '@/i18n/account'
import { INSIGHT_MESSAGES } from '@/i18n/insight'
import { useMessages, useSharedI18n } from '@/i18n/use-i18n'
import { now } from '@/lib/api'
import { useOrigin } from '@/lib/browser'
import { ADD, installCommand, loginCommand } from '@/lib/commands'
import { ms, num, size, time } from '@/lib/format'
import { expiry, modeOf, presence, protoOf, reach, verdict } from '@/lib/meaning'
import { toDevice, toService, type Look } from '@/lib/routes'
import { web } from '@/lib/safe'
import type { Device, Happening, Service } from '@/lib/types'
import { Events, Machine, Seen } from '@/hub/machine'
import { Back, Blank, Command, Fact, On, Pending, Stale, Table, Title } from '@/hub/pieces'
import { copy, DEVICES, eventsOf, TRAFFIC, useDevices, useMe, useSlot } from '@/hub/store'
import { Glance } from '@/hub/traffic'
import { removeDevice, renameDevice, revokeDevice } from './actions'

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

/** The traffic of the month against its limit, and what is left in packs. */
export function Traffic() {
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
      <small>{q ? t.usageQuotaHint : t.usageUnlimitedHint}</small>
      {u.spare > 0 && <small>{t.usageSpare(size(u.spare))}</small>}
    </>
  )
}

function Usage() {
  const { locale, t } = useMessages(ACCOUNT_MESSAGES)
  const { usage: u, limits: l } = useMe()
  return (
    <dl className="card use">
      <div>
        <dt>{t.usageDevices}</dt>
        <dd>{`${num(u.devices, locale)} / ${num(l.devices, locale)}`}</dd>
      </div>
      <div>
        <dt>{t.usageServices}</dt>
        <dd>
          {num(u.services, locale)}
          <small>{t.usageServicesMax(num(l.services, locale))}</small>
        </dd>
      </div>
      <div>
        <dt>{t.usageTraffic(u.period)}</dt>
        <dd>
          <Traffic />
          <small>
            <More />
          </small>
        </dd>
      </div>
    </dl>
  )
}

/** Says that the month's traffic is used up, whether packs carry the account on, and what can be done. */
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
      <a href={open} target="_blank" rel="noopener noreferrer">
        {open.replace(/^https?:\/\//, '')}
      </a>
    )
  const secret = s.address
  if (secret)
    return (
      <button
        type="button"
        className="link"
        aria-label={t.copyAddressAria(s.name)}
        onClick={() => copy(secret, t.copySecretToast)}
      >
        {t.copyAddress}
      </button>
    )
  return <span className="dim">{t.noPublicAddress}</span>
}

function Services({ of }: { of: Service[] }) {
  const { locale, t } = useMessages(ACCOUNT_MESSAGES)
  const devices = useDevices()
  const signin = loginCommand(useOrigin())
  return (
    <Table
      name="svc"
      heads={[t.svcColName, t.svcColState, t.svcColWho, t.svcColAddress, t.svcColTraffic]}
      num={4}
      rows={of.map((s) => {
        const v = verdict(s, signin, locale)
        const [mode, who] = modeOf(s.mode, locale)
        return {
          key: s.id,
          cells: [
            <>
              <a href={toService(s.id)}>{s.name}</a>
              <small>{protoOf(s.proto)}</small>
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
          ],
        }
      })}
    />
  )
}

function Adding({ d }: { d: Device }) {
  const { t } = useMessages(ACCOUNT_MESSAGES)
  return (
    <details>
      <summary>{t.addServiceSummary}</summary>
      <p>{t.addServiceIntro(d.name)}</p>
      {ADD.map((c) => (
        <Command key={c} text={c} />
      ))}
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

function DeviceCard({ d }: { d: Device }) {
  const { locale, t } = useMessages(ACCOUNT_MESSAGES)
  const { t: shared } = useSharedI18n()
  const p = presence(d, now(), locale)
  return (
    <section className="card dev">
      <div className="top">
        <h2>
          <a href={toDevice(d.id)}>{d.name}</a>
        </h2>
        <On tone={p.tone}>{p.label}</On>
        <small>{[p.more, d.platform, d.version && 'whale ' + d.version].filter(Boolean).join(' · ')}</small>
        <a className="btn" href={toDevice(d.id)} aria-label={t.manageDeviceAria(d.name)}>
          {shared.common.manage}
        </a>
      </div>
      <Offered d={d} />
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

export function ListView() {
  const { t } = useMessages(ACCOUNT_MESSAGES)
  const { data } = useSlot(DEVICES)
  const devices = useDevices()
  if (!data)
    return (
      <div>
        <Title>{t.titles.list}</Title>
        <Pending path={DEVICES} />
      </div>
    )
  return (
    <div>
      <Title>{t.titles.list}</Title>
      <Stale paths={[DEVICES]} />
      <Spent>
        <More />
      </Spent>
      {devices.length ? (
        <>
          <Usage />
          {devices.map((d) => (
            <DeviceCard key={d.id} d={d} />
          ))}
          <details className="card pad">
            <summary>{t.addAnotherDevice}</summary>
            <Steps />
          </details>
        </>
      ) : (
        <div className="card pad">
          <h2>{t.addFirstDeviceTitle}</h2>
          <p>{t.addFirstDeviceLead}</p>
          <Steps />
        </div>
      )}
    </div>
  )
}

/** The traffic on the page of a device: the last day, or the last month of one that is no longer there. */
export const lately = (id: string, gone: boolean): Look => ({ span: gone ? 'day' : 'hour', device: id })

/** A device that was taken out of the account leaves its records behind. */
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

export function DeviceView({ id, depth, deepen }: { id: string; depth: number; deepen: (depth: number) => void }) {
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
        sub={<On tone={p.tone}>{p.label}</On>}
        acts={
          <button type="button" onClick={() => renameDevice(d)}>
            {shared.common.rename}
          </button>
        }
      >
        {d.name}
      </Title>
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
      <div className="card pad">
        <dl className="kv">
          <Fact k={t.factState} more={p.more}>
            {p.label}
          </Fact>
          {!d.facts && (
            <>
              <Fact k={t.factSystem}>{d.platform || shared.common.notReported}</Fact>
              <Fact k={t.factVersion}>{d.version || shared.common.notReported}</Fact>
            </>
          )}
          <Fact k={t.factRtt}>{d.rttMs == null ? shared.common.noData : ms(d.rttMs, locale)}</Fact>
          <Fact k={t.factJoined}>{time(d.created)}</Fact>
          <Seen of={d} />
          <Fact k={t.factCertExpiry} more={end.more} tone={end.tone}>
            {end.value}
          </Fact>
          <Fact k={t.factDeviceId}>
            <code>{d.id}</code>
          </Fact>
        </dl>
      </div>
      <section className="sect">
        <h2>{t.sectionServices}</h2>
        <div className="card dev">
          <Offered d={d} />
        </div>
      </section>
      <Glance base={TRAFFIC} look={lately(id, false)} />
      <Machine of={d} />
      <Events path={eventsOf(id)} depth={depth} deepen={deepen} />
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
    </div>
  )
}
