import assert from 'node:assert/strict'
import { test } from 'node:test'
import { ACCOUNT_MESSAGES } from '../src/i18n/account.ts'
import { APPROVE_MESSAGES } from '../src/i18n/approve.ts'
import { GUIDE_MESSAGES } from '../src/i18n/guide.ts'
import { HOME_MESSAGES } from '../src/i18n/home.ts'
import { INSIGHT_MESSAGES } from '../src/i18n/insight.ts'
import { OPERATOR_MESSAGES } from '../src/i18n/operator.ts'
import { SCENARIOS } from '../src/i18n/scenarios.ts'
import { SHARED_MESSAGES } from '../src/i18n/shared.ts'
import { ago, ms, num, span } from '../src/lib/format.ts'
import { htmlLang, intlLocale, LOCALES, normalizeLocale } from '../src/lib/locale.ts'
import { expiry, modeOf, presence, reach, scopesOf, verdict } from '../src/lib/meaning.ts'

const NOW = Date.parse('2026-12-24T12:00:00Z')
const device = { id: 'd-1', name: 'office-mac' }

test('normalizeLocale maps language tags to zh or en', () => {
  for (const v of ['zh', 'zh-CN', 'zh-TW', 'zh_Hans']) assert.equal(normalizeLocale(v), 'zh')
  for (const v of ['en', 'en-US', 'en-GB', 'EN_au']) assert.equal(normalizeLocale(v), 'en')
  for (const v of [null, undefined, '', 'fr-FR', 'ja']) assert.equal(normalizeLocale(v), null)
  assert.equal(htmlLang('zh'), 'zh-CN')
  assert.equal(htmlLang('en'), 'en')
  assert.equal(intlLocale('zh'), 'zh-CN')
  assert.equal(intlLocale('en'), 'en-US')
})

test('English formatting helpers render cleanly', () => {
  assert.equal(span(30, 'en'), 'less than 1 min')
  assert.equal(span(120, 'en'), '2 min')
  assert.equal(span(3600, 'en'), '1 hr')
  assert.equal(span(7200, 'en'), '2 hrs')
  assert.equal(span(86400, 'en'), '1 day')
  assert.equal(span(86400 * 5, 'en'), '5 days')
  assert.equal(ago('2026-12-24T11:59:45Z', NOW, 'en'), 'just now')
  assert.equal(ago('2026-12-24T09:00:00Z', NOW, 'en'), '3 hrs ago')
  assert.equal(ms(0.04, 'en'), '< 0.1 ms')
  assert.equal(ms(15.4, 'en'), '15.4 ms')
  assert.equal(num(1234567, 'en'), '1,234,567')
})

test('English meanings cover every service state, mode, presence, and expiry', () => {
  for (const state of ['ready', 'target_down', 'not_served', 'device_offline', 'new', 'no_slots', 'paused', 'quota']) {
    const v = verdict({ state, name: 'orca', device }, 'whale login', 'en')
    assert.ok(v.label && v.text, state)
    assert.ok(!/[\u4e00-\u9fff]/.test(v.label), `expected English label for ${state}: ${v.label}`)
  }
  assert.equal(verdict({ state: 'custom', name: 'x', device }, 'whale login', 'en').label, 'Unknown state (custom)')
  assert.equal(modeOf('private', 'en')[0], 'Private')
  assert.equal(modeOf('login', 'en')[0], 'Login')
  assert.equal(modeOf('link', 'en')[0], 'Link')
  assert.equal(modeOf('public', 'en')[0], 'Public')
  assert.equal(reach({ allow: [], device }, [device], 'en'), 'All devices in account')
  assert.equal(reach({ allow: ['d-2'], device }, [device, { id: 'd-2', name: 'laptop' }], 'en'), 'Only laptop')
  assert.equal(reach({ allow: ['d-1'], device }, [device], 'en'), 'No other devices allowed')
  assert.equal(presence({ vacant: false, online: true, since: '2026-12-24T10:00:00Z', seen: null }, NOW, 'en').label, 'Online')
  assert.equal(presence({ vacant: true, online: false, since: null, seen: null }, NOW, 'en').label, 'No machine signed in')
  assert.equal(expiry({ vacant: false, expires: '2026-12-27T13:00:00Z' }, NOW, 'en').tone, 'warn')
  assert.equal(scopesOf('en').enroll?.[0], 'Enroll devices')
})

test('route-scoped message bundles stay structurally aligned across locales', () => {
  for (const bundle of [SHARED_MESSAGES, HOME_MESSAGES, GUIDE_MESSAGES, ACCOUNT_MESSAGES, APPROVE_MESSAGES, INSIGHT_MESSAGES, OPERATOR_MESSAGES]) {
    assert.deepEqual(Object.keys(bundle.en).sort(), Object.keys(bundle.zh).sort())
  }
  assert.deepEqual(
    Object.keys(OPERATOR_MESSAGES.en.auditActions).sort(),
    Object.keys(OPERATOR_MESSAGES.zh.auditActions).sort(),
  )
})

test('usage scenarios cover Orca, SSH, HTTP/HTTPS and more in every locale', () => {
  const required = ['orca', 'ssh', 'http']
  for (const locale of LOCALES) {
    const list = SCENARIOS[locale]
    const ids = list.map((s) => s.id)
    for (const id of required) assert.ok(ids.includes(id as (typeof ids)[number]), `${locale} missing scenario ${id}`)
    assert.ok(list.length >= 6, `${locale} should include rich usage scenarios`)
    for (const sc of list) {
      assert.ok(sc.title && sc.tagline && sc.methods.length > 0 && sc.tips.length > 0, `${locale}:${sc.id}`)
      for (const m of sc.methods) {
        assert.ok(m.hostSteps.length > 0 && m.clientSteps.length > 0, `${locale}:${sc.id}:${m.id}`)
      }
    }
  }
  assert.deepEqual(
    SCENARIOS.zh.map((s) => s.id),
    SCENARIOS.en.map((s) => s.id),
  )
})
