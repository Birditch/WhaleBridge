'use client'
// What the hub keeps about whoever is signed in.
import { ACCOUNT_MESSAGES } from '@/i18n/account'
import { INSIGHT_MESSAGES } from '@/i18n/insight'
import { useMessages } from '@/i18n/use-i18n'
import { Title } from '@/hub/pieces'
import { Person } from '@/hub/person'
import { useMe } from '@/hub/store'

export function MeView() {
  const { t } = useMessages(ACCOUNT_MESSAGES)
  const { t: insight } = useMessages(INSIGHT_MESSAGES)
  const me = useMe()
  return (
    <div>
      <Title sub={me.name && me.name !== me.login ? `${me.login} · ${me.name}` : me.login}>{t.titles.me}</Title>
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
