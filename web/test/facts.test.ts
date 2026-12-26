import assert from 'node:assert/strict'
import { test } from 'node:test'
import { factLines } from '../src/lib/facts.ts'
import type { Facts } from '../src/lib/types.ts'

const MAC: Facts = {
  system: 'darwin', release: 'macOS 27.2', kernel: '27.2.0', arch: 'arm64', cpus: 12, memoryGiB: 32,
  version: '0.6.0', package: 'homebrew', scope: 'user', manager: 'launchd', virtual: 'none',
  zone: 'Asia/Shanghai', offset: '+08:00', locale: 'zh_CN', direct: 'on', update: 'off',
}
const said = (f: Facts, first: Facts | null = null, locale: 'zh' | 'en' = 'zh') =>
  Object.fromEntries(factLines(f, first, locale).map((l) => [l.key, l.value]))

test('a computer is described in words', () => {
  assert.deepEqual(said(MAC), {
    system: 'macOS 27.2', version: '0.6.0', kernel: '27.2.0', cpu: 'arm64，12 个', memory: '32 GiB',
    virtual: '没有发现虚拟机或容器', zone: 'Asia/Shanghai（UTC+08:00）', locale: '中文（中国）', package: 'Homebrew',
    scope: '登录用户自己的后台服务', manager: 'launchd', direct: '允许', update: '没有开',
  })
  const en = factLines(MAC, null, 'en')
  assert.ok(en.every((l) => !/[\u4e00-\u9fff]/.test(l.label + l.value)), JSON.stringify(en))
})

test('what a computer could not tell is said to be so, never left empty or zero', () => {
  const nothing: Facts = {
    system: 'linux', release: '', kernel: '', arch: '', cpus: 0, memoryGiB: 0, version: '', package: '', scope: '', manager: '',
    virtual: '', zone: '', offset: '', locale: '', direct: '', update: '',
  }
  const { system, ...rest } = said(nothing)
  assert.equal(system, 'Linux', 'without a release the kind of system has to do')
  for (const [k, v] of Object.entries(rest)) assert.equal(v, '看不出来', k)
})

test('a time zone and its offset are told as far as they are known', () => {
  const zone = (zone: string, offset: string, locale: 'zh' | 'en' = 'zh') => said({ ...MAC, zone, offset }, null, locale).zone
  assert.equal(zone('Asia/Tokyo', ''), 'Asia/Tokyo')
  assert.equal(zone('', '-03:30'), '看不出名字（UTC-03:30）')
  assert.equal(zone('', '+00:00'), '看不出名字（UTC+00:00）', 'which is not the zone called UTC')
  assert.equal(zone('', '+00:00', 'en'), 'Name unknown (UTC+00:00)')
  assert.equal(zone('', ''), '看不出来')
  assert.equal(zone('', '', 'en'), 'Could not tell')
})

test('a computer has moved when its zone is another, not when the clock changed', () => {
  const was = (first: [string, string], now: [string, string]) =>
    factLines({ ...MAC, zone: now[0], offset: now[1] }, { ...MAC, zone: first[0], offset: first[1] }).find((l) => l.key === 'zone')!.was
  assert.equal(was(['Europe/Berlin', '+02:00'], ['Asia/Shanghai', '+08:00']), 'Europe/Berlin（UTC+02:00）')
  assert.equal(was(['Europe/Berlin', '+02:00'], ['Europe/Berlin', '+01:00']), undefined)
  assert.equal(was(['', ''], ['Asia/Shanghai', '+08:00']), undefined)
  assert.equal(was(['', '+08:00'], ['Asia/Shanghai', '+08:00']), undefined, 'only the name is new')
  assert.equal(was(['', '+02:00'], ['Asia/Shanghai', '+08:00']), '看不出名字（UTC+02:00）')
  assert.equal(was(['Asia/Shanghai', '+08:00'], ['', '']), 'Asia/Shanghai（UTC+08:00）')
})

test('a value nobody foresaw is shown as it came', () => {
  assert.equal(said({ ...MAC, package: 'nix', locale: 'C', system: 'freebsd', release: '' }).package, 'nix')
  assert.equal(said({ ...MAC, locale: 'POSIX' }).locale, 'POSIX')
  assert.equal(said({ ...MAC, package: 'constructor' }).package, 'constructor')
  assert.equal(said({ ...MAC, locale: 'de_AT.UTF-8@euro' }, null, 'en').locale, 'Austrian German')
})

test('only what is different now says what it was at first', () => {
  assert.ok(factLines(MAC, MAC).every((l) => !('was' in l)))
  const first = { ...MAC, release: 'macOS 26.1', version: '0.5.0', memoryGiB: 0 }
  assert.deepEqual(factLines(MAC, first).filter((l) => l.was).map((l) => [l.key, l.was]), [['system', 'macOS 26.1'], ['version', '0.5.0']])
})
