'use client'
// Mutations initiated from the personal account console, each with confirmation.
import { ACCOUNT_MESSAGES } from '@/i18n/account'
import { SHARED_MESSAGES } from '@/i18n/shared'
import { messageOf } from '@/lib/api'
import { currentLocale } from '@/lib/browser'
import { loginCommand } from '@/lib/commands'
import { ms } from '@/lib/format'
import { modeOf } from '@/lib/meaning'
import { accountRoute, toDevice } from '@/lib/routes'
import type { Device, Mode, Service } from '@/lib/types'
import { Field, Points, typed } from '@/hub/pieces'
import { ask, call, DEVICES, done, load, SERVICES, toast } from '@/hub/store'

const device = (d: Device) => DEVICES + '/' + encodeURIComponent(d.id)
const service = (s: Service) => SERVICES + encodeURIComponent(s.id)
const patch = (s: Service, change: { name?: string; paused?: boolean; mode?: string; allow?: string[] }) =>
  call('PATCH', service(s), change)

const acct = () => ACCOUNT_MESSAGES[currentLocale()]
const common = () => SHARED_MESSAGES[currentLocale()].common

export function renameDevice(d: Device) {
  const m = acct()
  ask({
    title: m.dlgRenameDeviceTitle,
    body: <Field label={m.dlgNameLabel} note={m.dlgRenameDeviceNote} value={d.name} />,
    yes: common().save,
    tone: 'primary',
    submit: async (f) => {
      await call('PATCH', device(d), { name: typed(f) })
      await done(acct().toastRenamed)
    },
  })
}

export function revokeDevice(d: Device) {
  const m = acct()
  const [p0, p1, [p2a, p2b], p3] = m.dlgRevokeDevicePoints
  ask({
    title: m.dlgRevokeDeviceTitle(d.name),
    body: (
      <Points
        of={[
          p0,
          p1,
          <>
            {p2a}
            <code>{loginCommand(location.origin)}</code>
            {p2b}
          </>,
          p3,
        ]}
      />
    ),
    yes: m.revokeKeyBtn,
    tone: 'danger',
    submit: async () => {
      await call('DELETE', device(d) + '/key')
      await done(acct().toastDeviceRevoked)
    },
  })
}

export function removeDevice(d: Device) {
  const locale = currentLocale()
  const m = ACCOUNT_MESSAGES[locale]
  const sep = locale === 'en' ? ', ' : '、'
  ask({
    title: m.dlgRemoveDeviceTitle(d.name),
    body: <Points of={m.dlgRemoveDevicePoints(d.services.length, d.services.map((s) => s.name).join(sep))} />,
    yes: m.removeDeviceBtn,
    tone: 'danger',
    submit: async () => {
      await call('DELETE', device(d))
      location.hash = '#/'
      await done(acct().toastDeviceRemoved)
    },
  })
}

export function renameService(s: Service) {
  const m = acct()
  ask({
    title: m.dlgRenameServiceTitle,
    body: <Field label={m.dlgNameLabel} note={m.dlgRenameServiceNote} value={s.name} />,
    yes: common().save,
    tone: 'primary',
    submit: async (f) => {
      await patch(s, { name: typed(f).trim() })
      await done(acct().toastRenamed)
    },
  })
}

export function pause(s: Service) {
  const m = acct()
  ask({
    title: m.dlgPauseServiceTitle(s.name),
    body: <Points of={m.dlgPauseServicePoints} />,
    yes: m.dlgPauseServiceYes,
    tone: 'danger',
    submit: async () => {
      await patch(s, { paused: true })
      await done(acct().toastServicePaused)
    },
  })
}

export async function resume(s: Service): Promise<void> {
  try {
    await patch(s, { paused: false })
    await done(acct().toastServiceResumed)
  } catch (e) {
    toast(acct().toastResumeFailed(messageOf(e)))
  }
}

export function removeService(s: Service) {
  const m = acct()
  ask({
    title: m.dlgRemoveServiceTitle(s.name),
    body: <Points of={m.dlgRemoveServicePoints(!!s.address)} />,
    yes: m.deleteServiceBtn,
    tone: 'danger',
    submit: async () => {
      await call('DELETE', service(s))
      const at = accountRoute(location.hash)
      if (at.view === 'service' && at.id === s.id) location.hash = toDevice(s.device.id)
      await done(acct().toastServiceRemoved)
    },
  })
}

export function readdress(s: Service, changed: () => void) {
  const m = acct()
  ask({
    title: m.dlgReaddressTitle(s.name),
    body: <Points of={m.dlgReaddressPoints} />,
    yes: m.rotateAddressBtn,
    tone: 'danger',
    submit: async () => {
      await call('POST', service(s) + '/address', {})
      changed()
      await done(acct().toastReaddressed)
    },
  })
}

export function narrow(s: Service, to: Mode) {
  const locale = currentLocale()
  const m = ACCOUNT_MESSAGES[locale]
  ask({
    title: m.dlgNarrowTitle(s.name, modeOf(to, locale)[0]),
    body: <Points of={m.dlgNarrowPoints(to === 'private')} />,
    yes: m.dlgNarrowYes,
    tone: 'danger',
    submit: async () => {
      await patch(s, { mode: to })
      await done(acct().toastNarrowed)
    },
  })
}

export function limit(s: Service, devices: Device[]) {
  const m = acct()
  const may = devices.filter((d) => d.id !== s.device.id && (!s.allow.length || s.allow.includes(d.id)))
  ask({
    title: m.dlgLimitTitle,
    body: (
      <>
        <p className="dim">{m.dlgLimitLead(!s.allow.length)}</p>
        <fieldset className="f">
          <legend>{m.dlgLimitLegend}</legend>
          {may.length ? (
            <div className="pick">
              {may.map((d) => (
                <label className="check" key={d.id}>
                  <input type="checkbox" name="d" value={d.id} defaultChecked />
                  <span>{d.name}</span>
                </label>
              ))}
            </div>
          ) : (
            <small>{m.dlgLimitEmpty}</small>
          )}
        </fieldset>
      </>
    ),
    yes: common().save,
    tone: 'primary',
    submit: async (f) => {
      const chosen = f.getAll('d').map(String)
      await patch(s, { allow: chosen.length ? chosen : [s.device.id] }) // its own device alone: nobody else
      await done(acct().toastAllowlistUpdated)
    },
  })
}

export async function probe(s: Service): Promise<void> {
  const locale = currentLocale()
  const m = ACCOUNT_MESSAGES[locale]
  try {
    const p = await call<Service['probe']>('POST', service(s) + '/probe', {}, 40000)
    toast(p.state === 'ok' ? m.toastProbeOk(ms(p.ms, locale)) : m.toastProbeFail(p.error))
  } catch (e) {
    toast(m.toastProbeError(messageOf(e)))
  }
  await load(DEVICES)
}
