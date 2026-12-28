'use client'
// Account profile, hub & relay endpoints, and sign-in records.
import { ACCOUNT_MESSAGES } from '@/i18n/account'
import { INSIGHT_MESSAGES } from '@/i18n/insight'
import { useMessages, useSharedI18n } from '@/i18n/use-i18n'
import { face } from '@/lib/safe'
import { Fact, Title } from '@/hub/pieces'
import { Person } from '@/hub/person'
import { copy, useMe } from '@/hub/store'
import { CopyIcon } from '@/parts/icons'

export function MeView() {
  const { t } = useMessages(ACCOUNT_MESSAGES)
  const { t: insight } = useMessages(INSIGHT_MESSAGES)
  const { t: shared } = useSharedI18n()
  const me = useMe()
  const src = face(me.avatar)
  const initial = (me.login || me.name || '?').slice(0, 1).toUpperCase()
  return (
    <div>
      <Title sub={me.name && me.name !== me.login ? `${me.login} · ${me.name}` : me.login}>{t.titles.me}</Title>
      <div className="card profile-card">
        {/* eslint-disable-next-line @next/next/no-img-element */}
        {src ? <img className="av av-lg" src={src} alt="" referrerPolicy="no-referrer" /> : <span className="av av-mono av-lg" aria-hidden="true">{initial}</span>}
        <div className="profile-meta">
          <h2>
            <span>{me.login}</span>
            <span className={me.admin ? 'pill warn' : 'pill acc'}>{me.admin ? t.meRoleAdmin : t.meRoleMember}</span>
          </h2>
          <p className="dim">
            {me.name && me.name !== me.login ? `${me.name} · ` : ''}ID {me.id}
          </p>
        </div>
        <a className="btn" href="#/billing">
          {t.tabBilling}
        </a>
      </div>
      <section className="sect">
        <h2>{t.meEndpointsHeading}</h2>
        <div className="card pad">
          <dl className="kv">
            <Fact k={t.meHubUrl}>
              <span className="addr">
                <code>{me.hub}</code>
                <button
                  type="button"
                  className="ghost icon"
                  aria-label={shared.common.copyLabel(t.meHubUrl, me.hub)}
                  onClick={() => void copy(me.hub, shared.common.copiedNamed(t.meHubUrl))}
                >
                  <CopyIcon className="icon-xs" />
                </button>
              </span>
            </Fact>
            <Fact k={t.meRelayAddr}>
              <span className="addr">
                <code>{me.relay}</code>
                <button
                  type="button"
                  className="ghost icon"
                  aria-label={shared.common.copyLabel(t.meRelayAddr, me.relay)}
                  onClick={() => void copy(me.relay, shared.common.copiedNamed(t.meRelayAddr))}
                >
                  <CopyIcon className="icon-xs" />
                </button>
              </span>
            </Fact>
            <Fact k={t.meTunnelDomain}>
              <code>{me.tunnel || shared.common.none}</code>
            </Fact>
          </dl>
        </div>
      </section>
      <section className="sect">
        <h2>{insight.person}</h2>
        <p className="lead dim">{t.meLead}</p>
        <Person of={me} />
        <p className="lead dim">
          {t.meElsewhere} <a href="#/">{t.tabDevices}</a>
        </p>
      </section>
    </div>
  )
}
