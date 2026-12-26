'use client'
// What was ordered on this hub, by whom, and what of it was paid.
import { useMemo, useState } from 'react'
import { OPERATOR_MESSAGES } from '@/i18n/operator'
import { useMessages, useSharedI18n } from '@/i18n/use-i18n'
import { channelOf, money, orderState, orderTitle } from '@/lib/billing'
import { currentLocale } from '@/lib/browser'
import { num, size, time } from '@/lib/format'
import { Act, Blank, On, Stale, Table, Title } from '@/hub/pieces'
import { hasData, load, toast, useSlot } from '@/hub/store'
import { MOST, ORDERS, USERS, type Sale, type Users } from './data'
import { FilterBar, Waiting } from './views'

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

  return (
    <>
      <Title sub={t.ordersSub(num(filtered.length, locale), num(orders.length, locale))}>{t.tabs.orders}</Title>
      <Stale paths={[path, USERS]} />
      {orders.length ? (
        <>
          <FilterBar
            query={query}
            onQuery={setQuery}
            placeholder={t.searchOrdersPlaceholder}
            filters={[
              ['all', t.filterAll],
              ['paid', orderState('paid', locale).label],
              ['pending', orderState('pending', locale).label],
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
                        {o.bytes && o.days ? <small>{t.ordersPack(size(o.bytes), o.days)}</small> : null}
                        <small className="mono">{o.id}</small>
                      </>,
                      logins.get(o.user) ?? 'ID ' + o.user,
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
              {depth < MOST && orders.length === depth && (
                <div className="pad">
                  <Act
                    run={async () => {
                      await load(ORDERS + MOST)
                      if (hasData(ORDERS + MOST)) deepen(MOST)
                      else toast(OPERATOR_MESSAGES[currentLocale()].auditLoadMoreFailed)
                    }}
                  >
                    {t.ordersLoadMore}
                  </Act>
                </div>
              )}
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
