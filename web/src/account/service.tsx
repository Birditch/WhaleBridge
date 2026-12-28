'use client'
import { useRef, useState } from 'react'
import { flushSync } from 'react-dom'
import { ACCOUNT_MESSAGES } from '@/i18n/account'
import { INSIGHT_MESSAGES } from '@/i18n/insight'
import { useMessages, useSharedI18n } from '@/i18n/use-i18n'
import { now } from '@/lib/api'
import { useOrigin } from '@/lib/browser'
import { loginCommand } from '@/lib/commands'
import { ago, ms, num, size, stamp, time } from '@/lib/format'
import { direct, MODE, modeOf, offers, protoOf, reach, verdict, WIDTH } from '@/lib/meaning'
import { toDevice, toTraffic } from '@/lib/routes'
import { masked, ref, safeToken, web } from '@/lib/safe'
import type { Mode, Service } from '@/lib/types'
import { ActivityIcon, CopyIcon, EditIcon, ExternalIcon, ZapIcon } from '@/parts/icons'
import { Act, Back, Command, Fact, On, Pending, Stale, Title } from '@/hub/pieces'
import { copy, DEVICES, useDevices, useMe, useSlot } from '@/hub/store'
import { limit, narrow, pause, probe, readdress, removeService, renameService, resume } from './actions'
import { Home, Missing } from './devices'

function Connect({ s }: { s: Service }) {
  const { t } = useMessages(ACCOUNT_MESSAGES)
  const targetRef = ref(s)
  const command = `whale connect ${targetRef}`
  const isPrivateHttp = s.proto === 'http' && s.mode === 'private'
  const isLikelySsh = s.proto === 'tcp' && /^ssh(?:[-_0-9]|$)/i.test(s.name)
  const sshUser = t.connectSshUserPlaceholder
  const sshHost = safeToken(s.device.name, s.name)
  const sshOneLiner = `ssh -o ProxyCommand='${command} --stdio' ${sshUser}@${sshHost}`
  const sshConfig = `Host ${sshHost}\n    User ${sshUser}\n    ProxyCommand ${command} --stdio`
  return (
    <div className="connect-block">
      <h3>{s.mode === 'private' ? t.connectPrimaryHeading : t.connectSecondaryHeading}</h3>
      <p className="dim">{isPrivateHttp ? t.connectHttpPrivateDesc : t.connectDesc}</p>
      <Command text={isPrivateHttp ? `${command} --listen 127.0.0.1:18080` : command} />
      {isPrivateHttp && <p className="dim">{t.connectHttpPrivateHint}</p>}
      {isLikelySsh && (
        <div className="connect-extra">
          <p className="dim">{t.connectSshHint}</p>
          <Command text={sshOneLiner} />
          <details>
            <summary>{t.connectSshConfigSummary}</summary>
            <Command text={sshConfig} />
          </details>
        </div>
      )}
      {s.proto === 'tcp' && !isLikelySsh && (
        <div className="connect-extra">
          <details>
            <summary>{t.connectSshGenericSummary}</summary>
            <p className="dim">{t.connectSshHint}</p>
            <Command text={sshOneLiner} />
            <Command text={sshConfig} />
          </details>
        </div>
      )}
      {s.proto === 'ws' && s.mode === 'link' && /^orca(?:[-_0-9]|$)/i.test(s.name) && (
        <div className="connect-extra">
          <p className="dim">{t.connectOrcaHint}</p>
          <Command text={'whale pair\nwhale pair --mobile'} />
        </div>
      )}
    </div>
  )
}

function Access({ s }: { s: Service }) {
  const { t } = useMessages(ACCOUNT_MESSAGES)
  const { t: shared } = useSharedI18n()
  const pre = useRef<HTMLPreElement>(null)
  const [shown, show] = useState(false)
  const address = s.address
  if (!address)
    return (
      <div className="card pad">
        <Connect s={s} />
      </div>
    )
  const secret = s.mode === 'link'
  const open = !secret || shown
  const page = web(address)
  return (
    <div className="card pad">
      <div className="cmd">
        <pre tabIndex={0} ref={pre} aria-label={open ? t.addressAriaVisible : t.addressAriaHidden}>
          {open ? address : masked(address)}
        </pre>
        {secret && (
          <button type="button" aria-pressed={open} onClick={() => show(!open)}>
            {open ? shared.common.hide : shared.common.show}
          </button>
        )}
        <button
          type="button"
          aria-label={t.copyAddressAria(s.name)}
          onClick={() =>
            copy(address, t.addressCopied, { reveal: () => flushSync(() => show(true)), pre: () => pre.current })
          }
        >
          <CopyIcon />
          <span>{shared.common.copy}</span>
        </button>
      </div>
      <div className="line">
        <p className="dim">
          {secret ? t.addressSecretDesc : s.mode === 'login' ? t.addressLoginDesc : t.addressPublicDesc}
        </p>
        {page && (
          <a className="btn primary" href={page} target="_blank" rel="noopener noreferrer">
            <span>{shared.common.open}</span>
            <ExternalIcon className="icon-sm" />
          </a>
        )}
        <button type="button" className="risky" onClick={() => readdress(s, () => show(false))}>
          {t.rotateAddressBtn}
        </button>
      </div>
      <p className="dim">{secret ? t.addressSecretTlsNote : t.addressHttpTlsNote}</p>
      <Connect s={s} />
    </div>
  )
}

function Range({ s }: { s: Service }) {
  const { locale, t } = useMessages(ACCOUNT_MESSAGES)
  const me = useMe()
  const devices = useDevices()
  const all = offers(s)
  const at = WIDTH.indexOf(s.mode)
  return (
    <>
      <ul className="card modes">
        {all.map((m) => {
          const mine = m === s.mode
          const wider = WIDTH.indexOf(m) > at
          const off = wider && s.proto === 'http' && !me.tunnel
          const [name, who] = modeOf(m, locale)
          return (
            <li key={m} aria-current={mine ? 'true' : undefined}>
              <div>
                <h3>{name}</h3>
                <p>
                  {who}
                  {off && t.noWebDomainSuffix}
                </p>
              </div>
              {mine ? (
                <span className="tag">{t.currentModeTag}</span>
              ) : (
                !wider &&
                m in MODE && (
                  <button type="button" aria-label={t.tightenAria(name)} onClick={() => narrow(s, m as Mode)}>
                    {t.tightenToThis}
                  </button>
                )
              )}
              {wider && !off && <Command text={`whale service update ${s.name} --mode ${m}`} />}
            </li>
          )
        })}
      </ul>
      <p className="dim">
        {s.proto === 'tcp'
          ? t.tcpOnlyPrivateNote
          : at < WIDTH.indexOf(all.at(-1) ?? '')
            ? t.widenOnDeviceNote(s.device.name)
            : t.widenAfterTightenNote}
      </p>
      <div className="card rows">
        <div className="line">
          <div>
            <h3>{t.allowedDevicesHeading(reach(s, devices, locale))}</h3>
            <p>{t.allowedDevicesDesc}</p>
          </div>
          <button type="button" onClick={() => limit(s, devices)}>
            {t.tightenAllowlistBtn}
          </button>
        </div>
        {s.allow.length > 0 && (
          <div className="line">
            <div>
              <p>{t.allowMoreHint(s.device.name)}</p>
              <Command text={`whale service update ${s.name} --allow all`} />
            </div>
          </div>
        )}
      </div>
    </>
  )
}

function Running({ s }: { s: Service }) {
  const { locale, t } = useMessages(ACCOUNT_MESSAGES)
  const { t: insight } = useMessages(INSIGHT_MESSAGES)
  const me = useMe()
  const { pool: p, probe: b, lastError: e, traffic } = s
  const [directly, directNote] = direct(s.direct, locale)
  const checked =
    b.state && stamp(b.at)
      ? b.state === 'ok'
        ? t.probeLatency(ago(b.at, now(), locale), ms(b.ms, locale))
        : t.probeErrorAt(ago(b.at, now(), locale), b.error)
      : ''
  return (
    <div className="card pad">
      <dl className="kv">
        <Fact k={t.factProto}>{protoOf(s.proto)}</Fact>
        <Fact k={t.factActiveStreams} more={t.factActiveStreamsMore(num(p.waiting, locale), num(me.limits.streams, locale))}>
          {num(p.active, locale)}
        </Fact>
        <Fact k={t.factIdleStreams} more={p.unverified ? t.factIdleUnverified(num(p.unverified, locale)) : t.factIdlePrewarmed}>
          {num(p.idle, locale)}
        </Fact>
        <Fact k={t.factDirect} more={directNote}>
          {directly}
        </Fact>
        <Fact k={t.factTotalStreams}>{num(traffic.streams, locale)}</Fact>
        <Fact k={t.factTrafficUp}>{size(traffic.up)}</Fact>
        <Fact k={t.factTrafficDown}>{size(traffic.down)}</Fact>
        <Fact k={t.factLastProbe} more={checked}>
          {b.state === 'ok' ? t.probeOk : b.state === 'fail' ? t.probeFail : t.probeNever}
        </Fact>
        <Fact k={t.factLastError} more={e && time(e.at)}>
          {e ? e.text || e.code : t.noRecord}
        </Fact>
        <Fact k={t.factAddedAt}>{time(s.created)}</Fact>
        <Fact k={t.factServiceId}>
          <code>{s.id}</code>
        </Fact>
      </dl>
      <div className="line">
        <p className="dim">{t.probeExplain}</p>
        <a className="btn" href={toTraffic({ service: s.id })}>
          {insight.glanceMore}
        </a>
        <Act className="primary" run={() => probe(s)}>
          <ActivityIcon className="icon-xs" />
          <span>{t.probeBtn}</span>
        </Act>
      </div>
    </div>
  )
}

export function ServiceView({ id }: { id: string }) {
  const { locale, t } = useMessages(ACCOUNT_MESSAGES)
  const { t: shared } = useSharedI18n()
  const { data } = useSlot(DEVICES)
  const devices = useDevices()
  const signin = loginCommand(useOrigin())
  const d = devices.find((d) => d.services.some((s) => s.id === id))
  const s = d?.services.find((s) => s.id === id)
  if (!d || !s)
    return (
      <div>
        <Home />
        {data ? <Missing what={t.missingServiceWord} /> : <Pending path={DEVICES} />}
      </div>
    )
  const v = verdict(s, signin, locale)
  const [modeName] = modeOf(s.mode, locale)
  const directCount = Number(s.direct) || 0
  return (
    <div>
      <Back href={toDevice(d.id)}>{d.name}</Back>
      <Title
        sub={
          <>
            <On tone={v.tone}>{v.label}</On>
            <span className="meta">
              {protoOf(s.proto)} · {modeName}
            </span>
          </>
        }
        acts={
          <>
            <Act run={() => probe(s)}>
              <ActivityIcon className="icon-xs" />
              <span>{t.probeBtn}</span>
            </Act>
            <button type="button" onClick={() => renameService(s)}>
              <EditIcon className="icon-xs" />
              <span>{shared.common.rename}</span>
            </button>
            {s.paused ? (
              <Act key="resume" className="primary" run={() => resume(s)}>
                {t.resumeServiceBtn}
              </Act>
            ) : (
              <button key="pause" type="button" onClick={() => pause(s)}>
                {shared.common.pause}
              </button>
            )}
          </>
        }
      >
        {s.name}
      </Title>
      <Stale paths={[DEVICES]} />
      <div className="card svc-flow">
        <div className="svc-node">
          <b>{t.svcFlowClient}</b>
          <small>{s.mode === 'private' ? reach(s, devices, locale) : modeName}</small>
        </div>
        <div className="svc-hop">→</div>
        <div className="svc-node svc-node-mid">
          <b>{t.svcFlowRelay}</b>
          <small>
            {`${num(s.pool.active, locale)} active · ${num(s.pool.idle, locale)} idle`}
          </small>
          {directCount > 0 && (
            <span className="pill ok">
              <ZapIcon className="icon-xs" />
              {t.svcFlowDirect(num(directCount, locale))}
            </span>
          )}
        </div>
        <div className="svc-hop">→</div>
        <div className="svc-node">
          <b>{d.name}</b>
          <small>{t.svcFlowDevice} · {protoOf(s.proto)}</small>
        </div>
      </div>
      <div className={'note' + (v.tone === 'err' || v.tone === 'warn' ? ' ' + v.tone : '')}>
        {v.text}
        {v.command && <Command text={v.command} />}
      </div>
      <section className="sect">
        <h2>{t.sectionHowToAccess}</h2>
        <Access s={s} />
      </section>
      <section className="sect">
        <h2>{t.sectionWhoCanAccess}</h2>
        <Range s={s} />
      </section>
      <section className="sect">
        <h2>{t.sectionRuntime}</h2>
        <Running s={s} />
      </section>
      <section className="sect">
        <h2>{t.sectionDelete}</h2>
        <div className="card rows">
          <div className="line">
            <div>
              <h3>{t.deleteServiceTitle}</h3>
              <p>{t.deleteServiceDesc}</p>
            </div>
            <button type="button" className="risky" onClick={() => removeService(s)}>
              {t.deleteServiceBtn}
            </button>
          </div>
        </div>
      </section>
    </div>
  )
}
