'use client'
// What was ordered on this hub, by whom, and what of it was paid.
import { useMemo, useState } from 'react'
import { OPERATOR_MESSAGES } from '@/i18n/operator'
import { useMessages, useSharedI18n } from '@/i18n/use-i18n'
import { channelOf, money, orderState, orderTitle } from '@/lib/billing'
import { num, size, time } from '@/lib/format'
import { toAccount } from '@/lib/routes'
import { Blank, CsvCopy, LoadMore, On, Stale, Stat, Stats, Table, Title } from '@/hub/pieces'
import { useSlot } from '@/hub/store'
import { ORDERS, USERS, type Sale, type Users } from './data'
import { FilterBar, Waiting } from './views'

/** Sums yuan strings in whole fen so paid revenue displays without floating-point drift. */
function sumYuan(amounts: string[]): string {
  let fen = 0
  for (const a of amounts) {
    const m = /^(\d{1,9})(?:\.(\d{1,2}))?$/.exec(a)
    if (m) fen += Number(m[1]) * 100 + Number((m[2] ?? '').padEnd(2, '0'))
  }
  return `${Math.floor(fen / 100)}.${String(fen % 100).padStart(2, '0')}`
}

export function OrdersView({ depth, deepen }: { depth: number; deepen: (depth: number) => void }) {
  const { locale, t } = useMessages(OPERATOR_MESSAGES)
  const { t: shared } = useSharedI18n()
  const path = ORDERS + depth
  const orders = useSlot<{ orders: Sale[] }>(path).data?.orders
  const usersSlot = useSlot<Users>(USERS)
  const users = usersSlot.data?.users
  const [query, setQuery] = useState('')
  const [state, setState] = useState('all')

  const logins = useMemo(() => new Map((users ?? []).map((u) => [u.id, u.login])), [users])

  const filtered = useMemo(() => {
    if (!orders) return []
    const q = query.trim().toLowerCase()
    return orders.filter((o) => {
      if (state !== 'all' && o.status !== state) return false
      if (!q) return true
      return [orderTitle(o, locale), logins.get(o.user) ?? `ID ${o.user}`, o.id, o.trade].some((x) => x.toLowerCase().includes(q))
    })
  }, [orders, query, state, logins, locale])

  // Wait for the accounts as well, so that nobody is a number for a moment.
  if (!orders || (!users && !usersSlot.error)) return <Waiting title={t.tabs.orders} path={orders ? USERS : path} />

  const paidOrders = orders.filter((o) => o.status === 'paid')
  const pendingCount = orders.filter((o) => o.status === 'pending').length
  const cancelledCount = orders.filter((o) => o.status === 'cancelled').length
  const paidRevenue = sumYuan(paidOrders.map((o) => o.amount))

  return (
    <>
      <Title
        sub={t.ordersSub(num(filtered.length, locale), num(orders.length, locale))}
        acts={
          <CsvCopy
            headers={[t.ordersColWhat, 'Order ID', t.ordersColUser, t.ordersColAmount, t.ordersColState, t.ordersColTime, t.ordersColTrade]}
            rows={filtered.map((o) => [
              orderTitle(o, locale),
              o.id,
              logins.get(o.user) ?? `ID ${o.user}`,
              `${o.amount} (${channelOf(o.channel, locale)})`,
              orderState(o.status, locale).label,
              o.created,
              o.trade,
            ])}
          />
        }
      >
        {t.tabs.orders}
      </Title>
      <Stale paths={[path, USERS]} />
      {orders.length ? (
        <>
          <Stats>
            <Stat k={t.ordersStatTotal}>{num(orders.length, locale)}</Stat>
            <Stat k={t.ordersStatPaid} tone="ok" more={t.ordersStatPaidSub(money(paidRevenue, locale))}>
              {num(paidOrders.length, locale)}
            </Stat>
            <Stat k={t.ordersStatPending} tone={pendingCount > 0 ? 'warn' : undefined}>
              {num(pendingCount, locale)}
            </Stat>
            <Stat k={t.ordersStatCancelled}>{num(cancelledCount, locale)}</Stat>
          </Stats>
          <FilterBar
            query={query}
            onQuery={setQuery}
            placeholder={t.searchOrdersPlaceholder}
            filters={[
              ['all', t.filterAll, orders.length],
              ['paid', orderState('paid', locale).label, paidOrders.length],
              ['pending', orderState('pending', locale).label, pendingCount],
              ...(cancelledCount > 0 ? ([['cancelled', orderState('cancelled', locale).label, cancelledCount]] as [string, string, number][]) : []),
            ]}
            active={state}
            onFilter={setState}
          />
          {filtered.length ? (
            <div className="card">
              <Table
                name="sales"
                heads={[t.ordersColWhat, t.ordersColUser, t.ordersColAmount, t.ordersColState, t.ordersColTime, t.ordersColTrade]}
                rows={filtered.map((o) => {
                  const s = orderState(o.status, locale)
                  return {
                    key: o.id,
                    cells: [
                      <>
                        {orderTitle(o, locale)}
                        {o.kind === 'devices' && o.devices && o.days ? (
                          <small>{t.ordersDevices(num(o.devices, locale), o.days)}</small>
                        ) : o.bytes && o.days ? (
                          <small>{t.ordersPack(size(o.bytes), o.days)}</small>
                        ) : null}
                        <small className="mono">{o.id}</small>
                      </>,
                      <a key="who" href={toAccount(o.user)}>
                        {logins.get(o.user) ?? 'ID ' + o.user}
                      </a>,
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
                      o.trade ? <code key="trade">{o.trade}</code> : <span className="dim">{shared.common.none}</span>,
                    ],
                  }
                })}
              />
              <LoadMore path={ORDERS} depth={depth} count={orders.length} deepen={deepen}>
                {t.ordersLoadMore}
              </LoadMore>
            </div>
          ) : (
            <div className="card pad dim">{t.noMatchingRows}</div>
          )}
        </>
      ) : (
        <Blank title={t.ordersEmptyTitle} text={t.ordersEmptyBody} />
      )}
    </>
  )
}
