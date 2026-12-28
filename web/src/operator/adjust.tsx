'use client'
// What an administrator changes about one account: its plan, the limits set
// for it alone, the note about it, and the traffic packs it is given.
import { useState } from 'react'
import { OPERATOR_MESSAGES } from '@/i18n/operator'
import { SHARED_MESSAGES } from '@/i18n/shared'
import { useMessages } from '@/i18n/use-i18n'
import { now } from '@/lib/api'
import {
  bytesOf, endOf, GIB, inUnit, limitName, limitValue, LIMITS, MIB, readLimits, sameLimits, TYPED, type Limit,
} from '@/lib/billing'
import { currentLocale } from '@/lib/browser'
import { day, num, size } from '@/lib/format'
import type { Billing, Limits } from '@/lib/types'
import { Points } from '@/hub/pieces'
import { ask, BILLING, call, done, load, useSlot } from '@/hub/store'
import { toUser, USERS, type DevicePack, type Pack, type User, type Users } from './data'

const msgs = () => OPERATOR_MESSAGES[currentLocale()]

/** Stands for a plan that has lapsed and is left as it is. No plan can be called this. */
const AS_IS = '-'

function OwnLimit({ k, set, given }: { k: Limit; set: number | undefined; given: number | null }) {
  const { locale, t } = useMessages(OPERATOR_MESSAGES)
  const [free, setFree] = useState(set === 0)
  const unit = TYPED[k]
  const name = limitName(k, locale)
  return (
    <div>
      <label className="f">
        {k === 'quota' ? t.adjustInGib(name) : k === 'rate' ? t.adjustInMibs(name) : name}
        <input
          name={k}
          inputMode={unit ? 'decimal' : 'numeric'}
          autoComplete="off"
          defaultValue={set ? (unit ? inUnit(set, unit) : set) : ''}
          placeholder={free ? '' : given === null ? t.adjustByPlan : limitValue(k, given, locale)}
          disabled={free}
        />
      </label>
      {unit && (
        <label className="check">
          <input type="checkbox" name={k + '.free'} checked={free} onChange={(e) => setFree(e.target.checked)} />
          <span>{limitValue(k, 0, locale)}</span>
        </label>
      )}
    </div>
  )
}

function AdjustForm({ u, all }: { u: User; all: Users }) {
  const { t } = useMessages(OPERATOR_MESSAGES)
  const written = u.lapsed ? AS_IS : (u.plan?.id ?? '')
  const [plan, setPlan] = useState(written)
  const [ending, setEnding] = useState(u.plan && !u.plan.until ? 'never' : 'day')
  // What the plans give is on the page they are bought from; the list of accounts only names them.
  const plans = useSlot<Billing>(BILLING).data?.plans
  const holds = plan !== '' && plan !== AS_IS
  const from: Limits | undefined = holds ? plans?.find((p) => p.id === plan)?.limits : all.base
  const given = (k: Limit): number | null =>
    from ? from[k] : plan === written && u.own?.[k] === undefined ? u.limits[k] : null
  return (
    <>
      <label className="f">
        {t.adjustPlan}
        <select name="plan" value={plan} onChange={(e) => setPlan(e.target.value)}>
          {u.lapsed && (
            <option value={AS_IS}>{t.adjustPlanAsIs(t.usersLapsed(u.lapsed, all.plans.find((p) => p.id === u.lapsed)?.name))}</option>
          )}
          <option value="">{t.usersNoPlan}</option>
          {all.plans.map((p) => (
            <option key={p.id} value={p.id}>
              {p.name}
            </option>
          ))}
        </select>
      </label>
      {holds && (
        <div className="pair">
          <label className="f">
            {t.adjustEnding}
            <select name="ending" value={ending} onChange={(e) => setEnding(e.target.value)}>
              <option value="day">{t.adjustEndingDay}</option>
              <option value="never">{t.adjustEndingNever}</option>
            </select>
          </label>
          {ending === 'day' && (
            <label className="f">
              {t.adjustUntil}
              <input type="date" name="until" min={day(now())} defaultValue={u.plan?.until ? day(u.plan.until) : ''} />
            </label>
          )}
        </div>
      )}
      <fieldset className="f">
        <legend>{t.adjustLimits}</legend>
        <small>{t.adjustLimitsNote}</small>
        <div className="pair">
          {LIMITS.map((k) => (
            <OwnLimit key={k} k={k} set={u.own?.[k]} given={given(k)} />
          ))}
        </div>
      </fieldset>
      <label className="f">
        {t.adjustNote}
        <small>{t.adjustNoteNote}</small>
        <input name="note" defaultValue={u.note} maxLength={200} autoComplete="off" />
      </label>
    </>
  )
}

/** What the form changes. What it leaves as it was is not sent, and so not written down as a change. */
function changes(u: User, f: FormData) {
  const m = msgs()
  const text = (name: string) => String(f.get(name) ?? '')
  const change: { plan?: { id: string; until: string }; limits?: Partial<Limits>; note?: string } = {}

  const plan = text('plan')
  if (plan === '') {
    if (u.plan || u.lapsed) change.plan = { id: '', until: '' }
  } else if (plan !== AS_IS) {
    const never = text('ending') === 'never'
    const until = never ? '' : endOf(text('until'))
    if (until === null) throw new Error(m.adjustUntilMissing)
    if (until && Date.parse(until) <= now()) throw new Error(m.adjustUntilPast)
    const was = u.plan?.until ? day(u.plan.until) : ''
    if (plan !== u.plan?.id || (until ? day(until) : '') !== was) change.plan = { id: plan, until }
  }

  const read = readLimits(text, (k) => f.has(k + '.free'))
  if (read.wrong) throw new Error(m.adjustWrong[read.wrong])
  if (!sameLimits(read.limits, u.own ?? {})) change.limits = read.limits

  const note = text('note').trim()
  if (note !== u.note) change.note = note
  return change
}

export function adjust(u: User, all: Users) {
  const m = msgs()
  void load(BILLING)
  ask({
    title: m.adjustTitle(u.login),
    body: <AdjustForm u={u} all={all} />,
    yes: SHARED_MESSAGES[currentLocale()].common.save,
    tone: 'primary',
    submit: async (f) => {
      const change = changes(u, f)
      if (!Object.keys(change).length) return
      await call('PATCH', toUser(u), change)
      await done(msgs().toastAdjusted(u.login), USERS)
    },
  })
}

// --- Traffic packs -----------------------------------------------------------------------

const leftIn = (p: Pack) => Math.max(0, p.bytes - p.used)

function takePack(u: User, p: Pack) {
  const m = msgs()
  const left = leftIn(p)
  ask({
    title: m.takePackTitle(u.login, size(p.bytes)),
    body: (
      <Points
        of={[
          ...(left ? [m.takePackLeft(size(left))] : []),
          ...(p.source === 'admin' ? [] : [m.takePackPaid(p.source)]),
          ...m.takePackPoints,
        ]}
      />
    ),
    yes: m.takePackBtn,
    tone: 'danger',
    submit: async () => {
      await call('DELETE', `${toUser(u)}/packs/${encodeURIComponent(p.id)}`)
      await done(msgs().toastPackTaken(u.login), USERS)
    },
  })
}

function PacksForm({ u }: { u: User }) {
  const { t } = useMessages(OPERATOR_MESSAGES)
  return (
    <>
      {u.packs.length ? (
        <ul className="packs">
          {u.packs.map((p) => (
            <li key={p.id} className="line">
              <div>
                <b>{leftIn(p) ? t.packLeft(size(leftIn(p)), size(p.bytes)) : t.packUsedUp(size(p.bytes))}</b>
                <small>{t.packUntil(day(p.expires))}</small>
                <small>{p.source === 'admin' ? t.packFromAdmin : t.packFromOrder(p.source)}</small>
              </div>
              <button
                type="button"
                className="sm risky"
                aria-label={t.takePackAria(size(p.bytes), day(p.expires))}
                onClick={() => takePack(u, p)}
              >
                {t.takePackBtn}
              </button>
            </li>
          ))}
        </ul>
      ) : (
        <p className="dim">{t.packsNone}</p>
      )}
      <fieldset className="f">
        <legend>{u.packs.length ? t.givePackMore : t.givePackHeading}</legend>
        <small>{t.givePackNote}</small>
        <div className="pair">
          <label className="f">
            {t.givePackSize}
            <input name="size" inputMode="decimal" autoComplete="off" />
          </label>
          <label className="f">
            {t.givePackDays}
            <input name="days" inputMode="numeric" defaultValue="365" autoComplete="off" />
          </label>
        </div>
      </fieldset>
    </>
  )
}

const LARGEST = 1024 * 1024 * GIB

export function givePack(u: User) {
  const m = msgs()
  ask({
    title: m.packsTitle(u.login),
    body: <PacksForm u={u} />,
    yes: m.givePackBtn,
    tone: 'primary',
    submit: async (f) => {
      const bytes = bytesOf(String(f.get('size')), GIB)
      if (bytes === null || bytes < MIB || bytes > LARGEST) throw new Error(msgs().givePackSizeWrong)
      const days = String(f.get('days')).trim()
      if (!/^\d{1,4}$/.test(days) || Number(days) < 1 || Number(days) > 3650) throw new Error(msgs().givePackDaysWrong)
      await call('POST', toUser(u) + '/packs', { bytes, days: Number(days) })
      await done(msgs().toastPackGiven(u.login, size(bytes)), USERS)
    },
  })
}

// --- Annual device slot packs ------------------------------------------------------------

function takeDevicePack(u: User, p: DevicePack) {
  const locale = currentLocale()
  const m = msgs()
  const count = num(p.count, locale)
  ask({
    title: m.takeDevicePackTitle(u.login, count),
    body: (
      <Points
        of={[
          ...(p.source === 'admin' ? [] : [m.takeDevicePackPaid(p.source)]),
          ...m.takeDevicePackPoints,
        ]}
      />
    ),
    yes: m.takeDevicePackBtn,
    tone: 'danger',
    submit: async () => {
      await call('DELETE', `${toUser(u)}/devices/${encodeURIComponent(p.id)}`)
      await done(msgs().toastDevicePackTaken(u.login), USERS)
    },
  })
}

function DevicePacksForm({ u }: { u: User }) {
  const { locale, t } = useMessages(OPERATOR_MESSAGES)
  const list = u.devicePacks ?? []
  return (
    <>
      {list.length ? (
        <ul className="packs">
          {list.map((p) => {
            const c = num(p.count, locale)
            return (
              <li key={p.id} className="line">
                <div>
                  <b>{t.devicePackCount(c)}</b>
                  <small>{t.packUntil(day(p.expires))}</small>
                  <small>{p.source === 'admin' ? t.packFromAdmin : t.packFromOrder(p.source)}</small>
                </div>
                <button
                  type="button"
                  className="sm risky"
                  aria-label={t.takeDevicePackAria(c, day(p.expires))}
                  onClick={() => takeDevicePack(u, p)}
                >
                  {t.takeDevicePackBtn}
                </button>
              </li>
            )
          })}
        </ul>
      ) : (
        <p className="dim">{t.devicePacksNone}</p>
      )}
      <fieldset className="f">
        <legend>{list.length ? t.giveDevicePackMore : t.giveDevicePackHeading}</legend>
        <small>{t.giveDevicePackNote}</small>
        <div className="pair">
          <label className="f">
            {t.giveDevicePackCount}
            <input name="count" inputMode="numeric" defaultValue="5" autoComplete="off" />
          </label>
          <label className="f">
            {t.giveDevicePackDays}
            <input name="days" inputMode="numeric" defaultValue="365" autoComplete="off" />
          </label>
        </div>
      </fieldset>
    </>
  )
}

export function giveDevicePack(u: User) {
  const m = msgs()
  ask({
    title: m.devicePacksTitle(u.login),
    body: <DevicePacksForm u={u} />,
    yes: m.giveDevicePackBtn,
    tone: 'primary',
    submit: async (f) => {
      const countText = String(f.get('count')).trim()
      const count = /^\d{1,3}$/.test(countText) ? Number(countText) : 0
      if (count < 1 || count > 500) throw new Error(msgs().giveDevicePackCountWrong)
      const daysText = String(f.get('days')).trim()
      const days = /^\d{1,4}$/.test(daysText) ? Number(daysText) : 0
      if (days < 1 || days > 3650) throw new Error(msgs().giveDevicePackDaysWrong)
      await call('POST', toUser(u) + '/devices', { count, days })
      await done(msgs().toastDevicePackGiven(u.login, num(count, currentLocale())), USERS)
    },
  })
}
