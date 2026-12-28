'use client'
// Complete Billing & Usage workspace:
// 1. Current usage & active holdings (plan, annual device add-ons, annual traffic packs)
// 2. 3-category Liquid Glass shop: Monthly Plans · Yearly Extra Devices · 1-Year Traffic Packs
// 3. Full payment flow: checkout modal with tactile presets, channel selection, return polling,
//    resume payment (with channel switch), and cancel pending orders.
import { useEffect, useState } from 'react'
import { ACCOUNT_MESSAGES } from '@/i18n/account'
import { useMessages } from '@/i18n/use-i18n'
import { HubError, now } from '@/lib/api'
import {
  alone, channelOf, differing, limitName, limitValue, LIMITS, money, orderState, orderTitle, times, type Limit,
} from '@/lib/billing'
import { currentLocale } from '@/lib/browser'
import { day, num, size, span, stamp, time } from '@/lib/format'
import type { Locale } from '@/lib/locale'
import { web } from '@/lib/safe'
import type { Billing, DeviceOffer, Held, Offer, Order, Plan } from '@/lib/types'
import { Fact, On, Pending, Points, Stale, Table, Title } from '@/hub/pieces'
import { ask, BILLING, call, done, load, refresh, useMe, useSlot } from '@/hub/store'
import { Spent, Traffic } from './devices'

const ORDERS = BILLING + '/orders'

const named = (of: Limit[], locale: Locale) => of.map((k) => limitName(k, locale)).join(locale === 'en' ? ', ' : '、')

// --- Coming back from paying ---------------------------------------------------------

const EVERY = 3000
const LONGEST = 120_000

function Returned({ id }: { id: string }) {
  const { locale, t } = useMessages(ACCOUNT_MESSAGES)
  const [order, setOrder] = useState<Order | null>(null)
  const [at, setAt] = useState<'asking' | 'waiting' | 'paid' | 'late' | 'lost'>('asking')
  const [round, setRound] = useState(0)
  useEffect(() => {
    const end = Date.now() + LONGEST
    let timer: ReturnType<typeof setTimeout> | undefined
    let gone = false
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
  if (at === 'paid' && order) {
    const body =
      order.kind === 'plan'
        ? t.backPaidPlan(orderTitle(order, locale))
        : order.kind === 'devices'
          ? t.backPaidDevices(orderTitle(order, locale))
          : t.backPaidPack(orderTitle(order, locale))
    return (
      <div className="note ok" role="status">
        <b>{t.backPaidTitle}</b>
        {body}
      </div>
    )
  }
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

// --- Checkout & Payment Dialogs --------------------------------------------------------

function Channels({ of, initial }: { of: string[]; initial?: string }) {
  const { locale, t } = useMessages(ACCOUNT_MESSAGES)
  const chosen = initial && of.includes(initial) ? initial : of[0]
  return (
    <fieldset className="f">
      <legend>{t.dlgBuyChannel}</legend>
      <div className="pay-channels">
        {of.map((c) => (
          <label className="pay-channel" key={c}>
            <input type="radio" name="channel" value={c} defaultChecked={c === chosen} />
            <span>{channelOf(c, locale)}</span>
          </label>
        ))}
      </div>
    </fieldset>
  )
}

const Total = ({ amount }: { amount: string }) => {
  const { locale, t } = useMessages(ACCOUNT_MESSAGES)
  return (
    <p className="total">
      <span>{t.dlgBuyTotal}</span>
      <output>{money(amount, locale)}</output>
    </p>
  )
}

function PlanForm({ p, most, channels, rules }: { p: Plan; most: number; channels: string[]; rules: string[] }) {
  const { t } = useMessages(ACCOUNT_MESSAGES)
  const [months, setMonths] = useState(1)
  const quick = [1, 3, 6, 12].filter((n) => n <= most)
  return (
    <>
      <label className="f">
        {t.dlgBuyMonths}
        <div className="quick-picks">
          {quick.map((n) => (
            <button key={n} type="button" className="quick-pick" aria-pressed={months === n} onClick={() => setMonths(n)}>
              {t.months(n)}
            </button>
          ))}
        </div>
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

function DeviceOfferForm({
  offer,
  mostYears,
  mostQty,
  channels,
}: {
  offer: DeviceOffer
  mostYears: number
  mostQty: number
  channels: string[]
}) {
  const { locale, t } = useMessages(ACCOUNT_MESSAGES)
  const [years, setYears] = useState(1)
  const [qty, setQty] = useState(1)
  const totalSlots = offer.count * qty
  const totalDays = offer.days * years
  const quickYears = [1, 2, 3, 5].filter((n) => n <= mostYears)
  return (
    <>
      <div className="pair">
        <label className="f">
          {t.dlgBuyYears}
          <select name="years" value={years} onChange={(e) => setYears(Number(e.target.value))}>
            {Array.from({ length: mostYears }, (_, i) => (
              <option key={i} value={i + 1}>
                {t.years(i + 1)}
              </option>
            ))}
          </select>
        </label>
        <label className="f">
          {t.dlgBuyQty}
          <select name="quantity" value={qty} onChange={(e) => setQty(Number(e.target.value))}>
            {Array.from({ length: mostQty }, (_, i) => (
              <option key={i} value={i + 1}>
                {t.qtyUnit(i + 1)}（+{num(offer.count * (i + 1), locale)}）
              </option>
            ))}
          </select>
        </label>
      </div>
      <div className="quick-picks">
        {quickYears.map((n) => (
          <button key={n} type="button" className="quick-pick" aria-pressed={years === n} onClick={() => setYears(n)}>
            {t.years(n)}
          </button>
        ))}
      </div>
      <Channels of={channels} />
      <Total amount={times(offer.price, years * qty)} />
      <Points of={[...t.ruleDevicePack(num(totalSlots, locale), totalDays), t.dlgBuyGateway]} />
    </>
  )
}

function PackOfferForm({
  offer,
  mostQty,
  channels,
  unlimited,
}: {
  offer: Offer
  mostQty: number
  channels: string[]
  unlimited: boolean
}) {
  const { t } = useMessages(ACCOUNT_MESSAGES)
  const [qty, setQty] = useState(1)
  const quickQty = [1, 2, 3, 5].filter((n) => n <= mostQty)
  return (
    <>
      <label className="f">
        {t.dlgBuyQty}
        <div className="quick-picks">
          {quickQty.map((n) => (
            <button key={n} type="button" className="quick-pick" aria-pressed={qty === n} onClick={() => setQty(n)}>
              {t.qtyUnit(n)} · {size(offer.bytes * n)}
            </button>
          ))}
        </div>
        <select name="quantity" value={qty} onChange={(e) => setQty(Number(e.target.value))}>
          {Array.from({ length: mostQty }, (_, i) => (
            <option key={i} value={i + 1}>
              {t.qtyUnit(i + 1)}（{size(offer.bytes * (i + 1))}）
            </option>
          ))}
        </select>
      </label>
      <Channels of={channels} />
      <Total amount={times(offer.price, qty)} />
      <Points of={[...(unlimited ? [t.packUseless] : []), ...t.rulePack(offer.days), t.dlgBuyGateway]} />
    </>
  )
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

async function openPayment(promise: Promise<{ pay: string }>) {
  let pay: string
  try {
    pay = (await promise).pay
  } catch (e) {
    if (e instanceof HubError && (e.status === 404 || e.status === 409)) void load(BILLING)
    throw e
  }
  const page = web(pay)
  if (!page) throw new Error(ACCOUNT_MESSAGES[currentLocale()].payBadAddress)
  location.assign(page)
  return <Leaving to={page} />
}

function place(product: string, f: FormData) {
  const body: Record<string, unknown> = {
    product,
    channel: String(f.get('channel')),
  }
  if (f.has('months')) body.months = Number(f.get('months'))
  if (f.has('years')) body.years = Number(f.get('years'))
  if (f.has('quantity')) body.quantity = Number(f.get('quantity'))
  return openPayment(call<{ pay: string }>('POST', ORDERS, body))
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

function buyDeviceOffer(o: DeviceOffer, b: Billing) {
  const m = ACCOUNT_MESSAGES[currentLocale()]
  ask({
    title: m.dlgBuyTitle(o.name),
    body: (
      <DeviceOfferForm
        offer={o}
        mostYears={b.mostYears ?? 10}
        mostQty={b.mostQuantity ?? 20}
        channels={b.channels}
      />
    ),
    yes: m.dlgBuyYes,
    tone: 'primary',
    submit: (f) => place(o.id, f),
  })
}

function buyPack(o: Offer, b: Billing) {
  const m = ACCOUNT_MESSAGES[currentLocale()]
  ask({
    title: m.dlgBuyTitle(o.name),
    body: (
      <PackOfferForm
        offer={o}
        mostQty={b.mostQuantity ?? 20}
        channels={b.channels}
        unlimited={!b.limits.quota}
      />
    ),
    yes: m.dlgBuyYes,
    tone: 'primary',
    submit: (f) => place(o.id, f),
  })
}

function resumePay(o: Order, b: Billing) {
  const locale = currentLocale()
  const m = ACCOUNT_MESSAGES[locale]
  ask({
    title: m.dlgResumePayTitle(orderTitle(o, locale)),
    body: (
      <>
        <Channels of={b.channels} initial={o.channel} />
        <Total amount={o.amount} />
        <Points of={[m.dlgBuyGateway]} />
      </>
    ),
    yes: m.dlgResumePayYes,
    tone: 'primary',
    submit: (f) => openPayment(call<{ pay: string }>('POST', `${ORDERS}/${encodeURIComponent(o.id)}/pay`, { channel: String(f.get('channel')) })),
  })
}

function cancelOrder(o: Order) {
  const locale = currentLocale()
  const m = ACCOUNT_MESSAGES[locale]
  ask({
    title: m.dlgCancelOrderTitle(orderTitle(o, locale)),
    body: <Points of={m.dlgCancelOrderPoints} />,
    yes: m.dlgCancelOrderYes,
    tone: 'danger',
    submit: async () => {
      await call('POST', `${ORDERS}/${encodeURIComponent(o.id)}/cancel`, {})
      await done(ACCOUNT_MESSAGES[currentLocale()].toastOrderCancelled, BILLING)
    },
  })
}

// --- The page --------------------------------------------------------------------------

function Having({ b }: { b: Billing }) {
  const { locale, t } = useMessages(ACCOUNT_MESSAGES)
  const { usage: u } = useMe()
  const l = b.limits
  const own = alone(b)
  const extraDevs = b.extraDevices ?? 0
  const devPacks = b.devicePacks ?? []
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
          {b.plan && <span className="pill acc">{t.shopMonthlyBadge}</span>}
        </div>
        <dl className="use">
          <div>
            <dt>{limitName('devices', locale)}</dt>
            <dd>
              {t.limitUsed(num(u.devices, locale), num(l.devices, locale))}
              {l.devices > 0 && (
                <meter min={0} max={l.devices} low={l.devices * 0.8} high={l.devices * 0.95} optimum={0} value={Math.min(u.devices, l.devices)} aria-hidden="true" />
              )}
              {extraDevs > 0 && <small>{t.haveExtraDevices(num(extraDevs, locale))}</small>}
            </dd>
          </div>
          <div>
            <dt>{limitName('keys', locale)}</dt>
            <dd>
              {t.limitUsed(num(u.keys, locale), num(l.keys, locale))}
              {l.keys > 0 && (
                <meter min={0} max={l.keys} low={l.keys * 0.8} high={l.keys * 0.95} optimum={0} value={Math.min(u.keys, l.keys)} aria-hidden="true" />
              )}
            </dd>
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
        {(devPacks.length > 0 || b.packs.length > 0) && (
          <div className="holding-packs">
            {devPacks.map((dp, i) => (
              <div className="holding-pack" key={`dp-${i}`}>
                <div className="holding-pack-top">
                  <b>{t.haveDevicePack(num(dp.count, locale))}</b>
                  <span className="pill acc">{t.shopYearlyBadge}</span>
                </div>
                <small>{t.haveDevicePackBody(day(dp.expires), span(Math.max(0, (stamp(dp.expires) - now()) / 1000), locale))}</small>
              </div>
            ))}
            {b.packs.map((p, i) => {
              const left = Math.max(0, p.bytes - p.used)
              const pctLeft = p.bytes > 0 ? Math.round((left / p.bytes) * 100) : 0
              return (
                <div className="holding-pack" key={`pk-${i}`}>
                  <div className="holding-pack-top">
                    <b>{t.havePack(size(left))}</b>
                    <span className="pill ok">{pctLeft}%</span>
                  </div>
                  <meter min={0} max={p.bytes} low={p.bytes * 0.8} high={p.bytes * 0.95} optimum={0} value={p.used} aria-hidden="true" />
                  <small>{t.havePackBody(size(p.bytes), day(p.expires))}</small>
                </div>
              )
            })}
          </div>
        )}
      </div>
    </section>
  )
}

function untilWhen(plan: Held | null, locale: Locale): string {
  const m = ACCOUNT_MESSAGES[locale]
  if (!plan) return m.haveNoPlanBody
  if (!plan.until) return m.haveForGood
  return m.haveUntil(day(plan.until), span(Math.max(0, (stamp(plan.until) - now()) / 1000), locale))
}

function FreePlanCard({ b, rows }: { b: Billing; rows: readonly Limit[] }) {
  const { locale, t } = useMessages(ACCOUNT_MESSAGES)
  const mine = !b.plan
  return (
    <li className="card plan plan-free" aria-current={mine ? 'true' : undefined}>
      <div className="line">
        <h3>{t.planFreeName}</h3>
        <span className={mine ? 'tag' : 'pill'}>{mine ? t.planFreeCurrent : t.planFreeBadge}</span>
      </div>
      <p className="plan-note dim">{t.planFreeNote}</p>
      <p className="price">
        {t.planFreePrice}
        <small>{' · ' + t.planFreeSub}</small>
      </p>
      <dl>
        {rows.map((k) => (
          <div key={k}>
            <dt>{t.planSpec[k]}</dt>
            <dd>{limitValue(k, b.base[k], locale)}</dd>
          </div>
        ))}
      </dl>
      {b.open && (
        <div className="plan-foot">
          <span className={mine ? 'plan-state active' : 'plan-state'}>{mine ? t.planFreeCurrent : t.planFreeSub}</span>
        </div>
      )}
    </li>
  )
}

function PlanCard({ p, b, rows }: { p: Plan; b: Billing; rows: readonly Limit[] }) {
  const { locale, t } = useMessages(ACCOUNT_MESSAGES)
  const mine = b.plan?.id === p.id
  const forGood = mine && !b.plan?.until
  const what = mine ? t.planRenewBtn : b.plan ? t.planSwitchBtn : t.planBuyBtn
  return (
    <li className="card plan" aria-current={mine ? 'true' : undefined}>
      <div className="line">
        <h3>{p.name}</h3>
        <span className={mine ? 'tag' : 'pill acc'}>{mine ? t.planYours : t.shopMonthlyBadge}</span>
      </div>
      <p className="plan-note dim">{p.note || '\u00A0'}</p>
      <p className="price">
        {money(p.price, locale)}
        <small>{t.planPerMonth}</small>
      </p>
      <dl>
        {rows.map((k) => {
          const boosted = p.limits[k] !== b.base[k]
          return (
            <div key={k}>
              <dt>{t.planSpec[k]}</dt>
              <dd data-up={boosted ? 'true' : undefined}>{limitValue(k, p.limits[k], locale)}</dd>
            </div>
          )
        })}
      </dl>
      {b.open &&
        (forGood ? (
          <div className="plan-foot">
            <span className="plan-state active">{t.planYoursForGood}</span>
          </div>
        ) : (
          <button
            type="button"
            className="primary"
            aria-label={t.buyAria(what, p.name)}
            onClick={() => buyPlan(p, b)}
          >
            {what}
          </button>
        ))}
    </li>
  )
}

type ShopCategory = 'plans' | 'devices' | 'packs'

function Buying({ b }: { b: Billing }) {
  const { locale, t } = useMessages(ACCOUNT_MESSAGES)
  const devOffers = b.deviceOffers ?? []
  const nothing = !b.plans.length && !devOffers.length && !b.offers.length

  // Show rate row only when base or at least one plan sets a rate cap, keeping every card cleanly aligned.
  const showRate = b.base.rate > 0 || b.plans.some((p) => p.limits.rate > 0)
  const planRows: readonly Limit[] = showRate ? LIMITS : LIMITS.filter((k) => k !== 'rate')
  const planColsClass = b.plans.length + 1 === 4 ? 'plans plans-4' : b.plans.length + 1 === 3 ? 'plans plans-3' : 'plans'

  const categories: { id: ShopCategory; label: string; sub: string; badge: string; count: number }[] = [
    ...(b.plans.length ? [{ id: 'plans' as const, label: t.shopTabPlans, sub: t.shopTabPlansSub, badge: t.shopMonthlyBadge, count: b.plans.length + 1 }] : []),
    ...(devOffers.length ? [{ id: 'devices' as const, label: t.shopTabDevices, sub: t.shopTabDevicesSub, badge: t.shopYearlyBadge, count: devOffers.length }] : []),
    ...(b.offers.length ? [{ id: 'packs' as const, label: t.shopTabPacks, sub: t.shopTabPacksSub, badge: t.shopAnnualValidBadge(b.offers[0]?.days ?? 365), count: b.offers.length }] : []),
  ]
  const [cat, setCat] = useState<ShopCategory>(categories[0]?.id ?? 'plans')
  const activeCat = categories.some((c) => c.id === cat) ? cat : (categories[0]?.id ?? 'plans')

  return (
    <>
      {(!b.open || nothing) && (
        <p className="note shop-notice">{b.open ? t.buyNothing : nothing ? t.offerClosedEmpty : t.offerClosed}</p>
      )}
      {!nothing && (
        <section className="sect">
          {categories.length > 1 && (
            <div className="shop-tabs" role="tablist" aria-label={t.buyHeading}>
              {categories.map((c) => (
                <button
                  key={c.id}
                  type="button"
                  role="tab"
                  className="shop-tab"
                  aria-selected={activeCat === c.id}
                  onClick={() => setCat(c.id)}
                >
                  <span className="shop-tab-top">
                    <b>{c.label}</b>
                    <span className="pill acc">{c.badge}</span>
                  </span>
                  <small>{c.sub}</small>
                </button>
              ))}
            </div>
          )}

          {activeCat === 'plans' && b.plans.length > 0 && (
            <div className="shop-panel">
              <h2>{b.open ? t.buyHeading : t.offerHeading}</h2>
              {b.open && <p className="dim lead">{t.buyIntro}</p>}
              <ul className={planColsClass}>
                <FreePlanCard b={b} rows={planRows} />
                {b.plans.map((p) => (
                  <PlanCard key={p.id} p={p} b={b} rows={planRows} />
                ))}
              </ul>
            </div>
          )}

          {activeCat === 'devices' && devOffers.length > 0 && (
            <div className="shop-panel">
              <h2>{t.devOffersHeading}</h2>
              <p className="dim lead">{t.devOffersIntro}</p>
              <ul className={devOffers.length === 3 ? 'plans plans-3' : 'plans'}>
                {devOffers.map((o) => (
                  <li key={o.id} className="card plan">
                    <div className="line">
                      <h3>{o.name}</h3>
                      <span className="pill acc">{t.shopYearlyBadge}</span>
                    </div>
                    <p className="plan-note dim">{o.note || '\u00A0'}</p>
                    <p className="price">
                      {money(o.price, locale)}
                      <small>{t.devPerYear}</small>
                    </p>
                    <dl>
                      <div>
                        <dt>{t.planSpec.devices}</dt>
                        <dd data-up="true">{t.devSlotsUnit(num(o.count, locale))}</dd>
                      </div>
                      <div>
                        <dt>{t.dlgBuyYears}</dt>
                        <dd>{t.shopAnnualValidBadge(o.days)}</dd>
                      </div>
                    </dl>
                    {b.open && (
                      <button
                        type="button"
                        className="primary"
                        aria-label={t.buyAria(t.planBuyBtn, o.name)}
                        onClick={() => buyDeviceOffer(o, b)}
                      >
                        {t.planBuyBtn}
                      </button>
                    )}
                  </li>
                ))}
              </ul>
            </div>
          )}

          {activeCat === 'packs' && b.offers.length > 0 && (
            <div className="shop-panel">
              <h2>{t.packsHeading}</h2>
              <p className="dim lead">{t.packsIntro}</p>
              {!b.limits.quota && <p className="note">{t.packUseless}</p>}
              <ul className={b.offers.length === 3 ? 'plans plans-3' : 'plans'}>
                {b.offers.map((o) => (
                  <li key={o.id} className="card plan">
                    <div className="line">
                      <h3>{o.name}</h3>
                      <span className="pill ok">{t.shopAnnualValidBadge(o.days)}</span>
                    </div>
                    <p className="plan-note dim">{o.note || '\u00A0'}</p>
                    <p className="price">{money(o.price, locale)}</p>
                    <dl>
                      <div>
                        <dt>{t.packQuotaLabel}</dt>
                        <dd data-up="true">{size(o.bytes)}</dd>
                      </div>
                      <div>
                        <dt>{t.keysColExpiry}</dt>
                        <dd>{t.shopAnnualValidBadge(o.days)}</dd>
                      </div>
                    </dl>
                    {b.open && (
                      <button
                        type="button"
                        className="primary"
                        aria-label={t.buyAria(t.planBuyBtn, o.name)}
                        onClick={() => buyPack(o, b)}
                      >
                        {t.planBuyBtn}
                      </button>
                    )}
                  </li>
                ))}
              </ul>
            </div>
          )}
        </section>
      )}
    </>
  )
}

function Orders({ b }: { b: Billing }) {
  const { locale, t } = useMessages(ACCOUNT_MESSAGES)
  if (!b.open && !b.orders.length) return null
  const hasActions = b.open && b.orders.some((o) => o.status === 'pending')
  const heads = [
    t.ordersColWhat,
    t.ordersColAmount,
    t.ordersColState,
    t.ordersColTime,
    ...(hasActions ? [t.ordersColActions] : []),
  ]
  return (
    <section className="sect">
      <h2>{t.ordersHeading}</h2>
      {b.orders.length ? (
        <div className="card">
          <Table
            name="orders"
            heads={heads}
            rows={b.orders.map((o) => {
              const s = orderState(o.status, locale)
              return {
                key: o.id,
                cells: [
                  <>
                    {orderTitle(o, locale)}
                    <small className="mono">{o.id}</small>
                  </>,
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
                  ...(hasActions
                    ? [
                        o.status === 'pending' ? (
                          <div key="acts" className="acts tight">
                            <button type="button" className="sm primary" onClick={() => resumePay(o, b)}>
                              {t.orderResumePayBtn}
                            </button>
                            <button type="button" className="sm risky" onClick={() => cancelOrder(o)}>
                              {t.orderCancelBtn}
                            </button>
                          </div>
                        ) : (
                          <span key="none" className="dim">
                            –
                          </span>
                        ),
                      ]
                    : []),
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
  const sells = data?.open && data.plans.length + (data.deviceOffers?.length ?? 0) + data.offers.length > 0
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
