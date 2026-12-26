'use client'
// What the account has now, what can be bought, and what was ordered.
import { useEffect, useState } from 'react'
import { ACCOUNT_MESSAGES } from '@/i18n/account'
import { useMessages } from '@/i18n/use-i18n'
import { HubError, now } from '@/lib/api'
import {
  alone, channelOf, differing, limitName, limitValue, money, orderState, orderTitle, times, type Limit,
} from '@/lib/billing'
import { currentLocale } from '@/lib/browser'
import { day, num, size, span, stamp, time } from '@/lib/format'
import type { Locale } from '@/lib/locale'
import { web } from '@/lib/safe'
import type { Billing, Held, Offer, Order, Plan } from '@/lib/types'
import { Fact, On, Pending, Points, Stale, Table, Title } from '@/hub/pieces'
import { ask, BILLING, call, load, refresh, useMe, useSlot } from '@/hub/store'
import { Spent, Traffic } from './devices'

const ORDERS = BILLING + '/orders'

const named = (of: Limit[], locale: Locale) => of.map((k) => limitName(k, locale)).join(locale === 'en' ? ', ' : '、')

// --- Coming back from paying ---------------------------------------------------------

const EVERY = 3000
const LONGEST = 120_000

/**
 * What became of the order somebody has just come back from paying. The
 * gateway tells the hub in its own time, so this asks until it has, and stops
 * asking after two minutes.
 */
function Returned({ id }: { id: string }) {
  const { locale, t } = useMessages(ACCOUNT_MESSAGES)
  const [order, setOrder] = useState<Order | null>(null)
  const [at, setAt] = useState<'asking' | 'waiting' | 'paid' | 'late' | 'lost'>('asking')
  const [round, setRound] = useState(0)
  useEffect(() => {
    const end = Date.now() + LONGEST
    let timer: ReturnType<typeof setTimeout> | undefined
    let gone = false
    // Seen to its end: loading the page again does not start over.
    const settle = () => history.replaceState(null, '', '#/billing')
    const look = async () => {
      try {
        const o = await call<Order>('GET', ORDERS + '/' + encodeURIComponent(id))
        if (gone) return
        setOrder(o)
        if (o.status === 'paid') {
          settle()
          setAt('paid')
          await refresh(BILLING)
          return
        }
      } catch (e) {
        if (gone) return
        if (e instanceof HubError && e.status === 404) {
          settle()
          setAt('lost')
          return
        }
        // Anything else may pass: ask again.
      }
      const over = Date.now() >= end
      setAt(over ? 'late' : 'waiting')
      if (!over) timer = setTimeout(look, EVERY)
    }
    void look()
    return () => {
      gone = true
      clearTimeout(timer)
    }
  }, [id, round])

  if (at === 'asking') return null
  if (at === 'paid' && order)
    return (
      <div className="note ok" role="status">
        <b>{t.backPaidTitle}</b>
        {(order.kind === 'plan' ? t.backPaidPlan : t.backPaidPack)(orderTitle(order, locale))}
      </div>
    )
  if (at === 'lost')
    return (
      <div className="note warn" role="status">
        <b>{t.backLostTitle}</b>
        {t.backLostBody}
      </div>
    )
  if (at === 'late')
    return (
      <div className="note warn line" role="status">
        <div>
          <b>{t.backLateTitle}</b>
          {t.backLateBody}
        </div>
        <button
          type="button"
          onClick={() => {
            setAt('waiting')
            setRound(round + 1)
          }}
        >
          {t.backLateBtn}
        </button>
      </div>
    )
  return (
    <div className="note" role="status">
      <b>{t.backWaitingTitle}</b>
      {t.backWaitingBody}
    </div>
  )
}

// --- Buying ----------------------------------------------------------------------------

function Channels({ of }: { of: string[] }) {
  const { locale, t } = useMessages(ACCOUNT_MESSAGES)
  return (
    <fieldset className="f">
      <legend>{t.dlgBuyChannel}</legend>
      {of.map((c, i) => (
        <label className="check" key={c}>
          <input type="radio" name="channel" value={c} defaultChecked={i === 0} />
          <span>{channelOf(c, locale)}</span>
        </label>
      ))}
    </fieldset>
  )
}

const Total = ({ amount }: { amount: string }) => {
  const { locale, t } = useMessages(ACCOUNT_MESSAGES)
  return (
    <p className="total">
      {t.dlgBuyTotal} <output>{money(amount, locale)}</output>
    </p>
  )
}

function PlanForm({ p, most, channels, rules }: { p: Plan; most: number; channels: string[]; rules: string[] }) {
  const { t } = useMessages(ACCOUNT_MESSAGES)
  const [months, setMonths] = useState(1)
  return (
    <>
      <label className="f">
        {t.dlgBuyMonths}
        <select name="months" value={months} onChange={(e) => setMonths(Number(e.target.value))}>
          {Array.from({ length: most }, (_, i) => (
            <option key={i} value={i + 1}>
              {t.months(i + 1)}
            </option>
          ))}
        </select>
      </label>
      <Channels of={channels} />
      <Total amount={times(p.price, months)} />
      <Points of={rules} />
    </>
  )
}

/** Writes the order down and leaves for the page where it is paid. */
async function place(product: string, f: FormData) {
  let pay: string
  try {
    pay = (
      await call<{ pay: string }>('POST', ORDERS, {
        product,
        months: Number(f.get('months') ?? 1),
        channel: String(f.get('channel')),
      })
    ).pay
  } catch (e) {
    // What is on offer has changed: show what it is now behind the dialog.
    if (e instanceof HubError && (e.status === 404 || e.status === 409)) void load(BILLING)
    throw e
  }
  const page = web(pay)
  if (!page) throw new Error(ACCOUNT_MESSAGES[currentLocale()].payBadAddress)
  location.assign(page)
  return <Leaving to={page} />
}

function Leaving({ to }: { to: string }) {
  const { t } = useMessages(ACCOUNT_MESSAGES)
  return (
    <div>
      <h2 id="dlgT">{t.payOpeningTitle}</h2>
      <p className="dim">{t.payOpeningBody}</p>
      <div className="foot">
        <a className="btn primary" href={to}>
          {t.payOpeningBtn}
        </a>
      </div>
    </div>
  )
}

function buyPlan(p: Plan, b: Billing) {
  const locale = currentLocale()
  const m = ACCOUNT_MESSAGES[locale]
  const held = b.plan
  const renews = held?.id === p.id
  const fixed = alone(b).filter((k) => differing(p.limits, b.base).includes(k))
  const rules = [
    !held
      ? m.ruleNew
      : !held.until
        ? m.ruleGone(held.name, p.name)
        : renews
          ? m.ruleRenew(p.name, day(held.until))
          : m.ruleSwitch(held.name, p.name),
    ...(fixed.length ? [m.ruleAlone(named(fixed, locale))] : []),
    m.dlgBuyGateway,
  ]
  ask({
    title: (renews ? m.dlgRenewTitle : held ? m.dlgSwitchTitle : m.dlgBuyTitle)(p.name),
    body: <PlanForm p={p} most={b.mostMonths} channels={b.channels} rules={rules} />,
    yes: m.dlgBuyYes,
    tone: 'primary',
    submit: (f) => place(p.id, f),
  })
}

function buyPack(o: Offer, b: Billing) {
  const m = ACCOUNT_MESSAGES[currentLocale()]
  ask({
    title: m.dlgBuyTitle(o.name),
    body: (
      <>
        <Channels of={b.channels} />
        <Total amount={o.price} />
        <Points of={[...(b.limits.quota ? [] : [m.packUseless]), ...m.rulePack(o.days), m.dlgBuyGateway]} />
      </>
    ),
    yes: m.dlgBuyYes,
    tone: 'primary',
    submit: (f) => place(o.id, f),
  })
}

// --- The page --------------------------------------------------------------------------

function Having({ b }: { b: Billing }) {
  const { locale, t } = useMessages(ACCOUNT_MESSAGES)
  const { usage: u } = useMe()
  const l = b.limits
  const own = alone(b)
  const fact = (k: Limit) => <Fact k={limitName(k, locale)}>{limitValue(k, l[k], locale)}</Fact>
  return (
    <section className="sect">
      <h2>{t.haveHeading}</h2>
      <div className="card rows">
        <div className="line">
          <div>
            <h3>{b.plan ? b.plan.name : t.haveNoPlan}</h3>
            <p>{untilWhen(b.plan, locale)}</p>
            {own.length > 0 && <p>{t.haveAlone(named(own, locale))}</p>}
          </div>
        </div>
        <dl className="use">
          <div>
            <dt>{limitName('devices', locale)}</dt>
            <dd>{t.limitUsed(num(u.devices, locale), num(l.devices, locale))}</dd>
          </div>
          <div>
            <dt>{limitName('keys', locale)}</dt>
            <dd>{t.limitUsed(num(u.keys, locale), num(l.keys, locale))}</dd>
          </div>
          <div>
            <dt>{t.usageTraffic(u.period)}</dt>
            <dd>
              <Traffic />
            </dd>
          </div>
        </dl>
        <div className="pad">
          <dl className="kv three">
            {fact('services')}
            {fact('streams')}
            {fact('rate')}
          </dl>
        </div>
        {b.packs.map((p, i) => (
          <div className="line" key={i}>
            <div>
              <h3>{t.havePack(size(p.bytes - p.used))}</h3>
              <p>{t.havePackBody(size(p.bytes), day(p.expires))}</p>
            </div>
          </div>
        ))}
      </div>
    </section>
  )
}

/** Until when a plan is held, in a sentence. */
function untilWhen(plan: Held | null, locale: Locale): string {
  const m = ACCOUNT_MESSAGES[locale]
  if (!plan) return m.haveNoPlanBody
  if (!plan.until) return m.haveForGood
  return m.haveUntil(day(plan.until), span(Math.max(0, (stamp(plan.until) - now()) / 1000), locale))
}

function PlanCard({ p, b }: { p: Plan; b: Billing }) {
  const { locale, t } = useMessages(ACCOUNT_MESSAGES)
  const mine = b.plan?.id === p.id
  const forGood = mine && !b.plan?.until
  const what = mine ? t.planRenewBtn : b.plan ? t.planSwitchBtn : t.planBuyBtn
  const differs = differing(p.limits, b.base)
  return (
    <li className="card plan" aria-current={mine ? 'true' : undefined}>
      <div className="line">
        <h3>{p.name}</h3>
        {mine && <span className="tag">{t.planYours}</span>}
      </div>
      {p.note && <p className="dim">{p.note}</p>}
      <p className="price">
        {money(p.price, locale)}
        <small>{t.planPerMonth}</small>
      </p>
      <dl>
        {differs.map((k) => (
          <div key={k}>
            <dt>{limitName(k, locale)}</dt>
            <dd>
              {limitValue(k, p.limits[k], locale)}
              <small>{t.planInstead(limitValue(k, b.base[k], locale))}</small>
            </dd>
          </div>
        ))}
      </dl>
      <p className="dim">{t.planRest}</p>
      {b.open &&
        (forGood ? (
          <p className="dim">{t.planYoursForGood}</p>
        ) : (
          <button
            type="button"
            className={b.plan && !mine ? undefined : 'primary'}
            aria-label={t.buyAria(what, p.name)}
            onClick={() => buyPlan(p, b)}
          >
            {what}
          </button>
        ))}
    </li>
  )
}

function Buying({ b }: { b: Billing }) {
  const { locale, t } = useMessages(ACCOUNT_MESSAGES)
  const nothing = !b.plans.length && !b.offers.length
  return (
    <>
      {(!b.open || nothing) && (
        <p className="note">{b.open ? t.buyNothing : nothing ? t.offerClosedEmpty : t.offerClosed}</p>
      )}
      {b.plans.length > 0 && (
        <section className="sect">
          <h2>{b.open ? t.buyHeading : t.offerHeading}</h2>
          {b.open && <p className="dim lead">{t.buyIntro}</p>}
          <ul className="plans">
            {b.plans.map((p) => (
              <PlanCard key={p.id} p={p} b={b} />
            ))}
          </ul>
        </section>
      )}
      {b.offers.length > 0 && (
        <section className="sect">
          <h2>{t.packsHeading}</h2>
          <p className="dim lead">{t.packsIntro}</p>
          {!b.limits.quota && <p className="note">{t.packUseless}</p>}
          <div className="card rows">
            {b.offers.map((o) => (
              <div className="line" key={o.id}>
                <div>
                  <h3>{o.name}</h3>
                  <p>{t.packBody(size(o.bytes), o.days)}</p>
                  {o.note && <p>{o.note}</p>}
                </div>
                <p className="price">{money(o.price, locale)}</p>
                {b.open && (
                  <button type="button" aria-label={t.buyAria(t.planBuyBtn, o.name)} onClick={() => buyPack(o, b)}>
                    {t.planBuyBtn}
                  </button>
                )}
              </div>
            ))}
          </div>
        </section>
      )}
    </>
  )
}

function Orders({ b }: { b: Billing }) {
  const { locale, t } = useMessages(ACCOUNT_MESSAGES)
  if (!b.open && !b.orders.length) return null
  return (
    <section className="sect">
      <h2>{t.ordersHeading}</h2>
      {b.orders.length ? (
        <div className="card">
          <Table
            name="orders"
            heads={[t.ordersColWhat, t.ordersColAmount, t.ordersColState, t.ordersColTime]}
            rows={b.orders.map((o) => {
              const s = orderState(o.status, locale)
              return {
                key: o.id,
                cells: [
                  orderTitle(o, locale),
                  <>
                    {money(o.amount, locale)}
                    <small>{channelOf(o.channel, locale)}</small>
                  </>,
                  <On key="state" tone={s.tone}>
                    {s.label}
                  </On>,
                  <>
                    {time(o.created)}
                    {o.paid && <small>{t.ordersPaidAt(time(o.paid))}</small>}
                  </>,
                ],
              }
            })}
          />
          {b.orders.some((o) => o.status === 'pending') && <p className="dim pad">{t.ordersPendingNote}</p>}
        </div>
      ) : (
        <p className="card pad dim">{t.ordersNone}</p>
      )}
    </section>
  )
}

export function BillingView({ order }: { order?: string }) {
  const { t } = useMessages(ACCOUNT_MESSAGES)
  const { usage } = useMe()
  const { data } = useSlot<Billing>(BILLING)
  const sells = data?.open && data.plans.length + data.offers.length > 0
  // The number leaves the address once the order is settled; what is said about it stays.
  const [back, setBack] = useState(order)
  if (order && order !== back) setBack(order)
  return (
    <div>
      <Title>{t.titles.billing}</Title>
      {back && <Returned key={back} id={back} />}
      {data ? (
        <>
          <Stale paths={[BILLING]} />
          <Spent>{sells && !usage.spare && t.quotaBuyHint}</Spent>
          <Having b={data} />
          <Buying b={data} />
          <Orders b={data} />
        </>
      ) : (
        <Pending path={BILLING} />
      )}
    </div>
  )
}
