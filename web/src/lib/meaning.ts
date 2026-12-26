// What the hub's answers mean to a person: states, access modes, who may connect.
import { ago, day, elapsed, num, span, stamp } from './format.ts'
import { DEFAULT_LOCALE, type Locale } from './locale.ts'
import type { Device, Mode, Service } from './types.ts'

export type Tone = 'ok' | 'warn' | 'err' | 'off' | 'pause'

export const MODE: Record<Mode, [name: string, who: string]> = {
  private: ['私有', '你账号里的设备，用 whale connect 连接'],
  login: ['登录后访问', '只有你自己，打开时用你的 GitHub 账号登录'],
  link: ['凭地址访问', '拿到地址的任何人'],
  public: ['公开', '任何人'],
}

const MODE_EN: Record<Mode, [name: string, who: string]> = {
  private: ['Private', 'Devices in your account via whale connect'],
  login: ['Login', 'Only you: open it and sign in with your GitHub account'],
  link: ['Link', 'Anyone with the secret address'],
  public: ['Public', 'Anyone on the internet'],
}

export const modeOf = (mode: string, locale: Locale = DEFAULT_LOCALE): [string, string] => {
  const table = locale === 'en' ? MODE_EN : MODE
  return table[mode as Mode] ?? [mode, '']
}

/** From closed to open. */
export const WIDTH: readonly string[] = ['private', 'login', 'link', 'public']

const OFFERS: Record<string, string[]> = {
  tcp: ['private'],
  udp: ['private'],
  http: ['private', 'login', 'public'],
  ws: ['private', 'link'],
}
export const offers = (s: Pick<Service, 'proto' | 'mode'>): string[] => OFFERS[s.proto] ?? [s.mode]

const PROTO: Record<string, string> = { tcp: 'TCP', udp: 'UDP', http: 'HTTP', ws: 'WebSocket' }
export const protoOf = (proto: string): string => PROTO[proto] ?? proto

/**
 * How many computers are connected to a service directly, and what that
 * means: what they carry does not pass through the relay, so it is in none
 * of the traffic figures.
 */
export const direct = (n: number | undefined, locale: Locale = DEFAULT_LOCALE): [count: string, note: string] => {
  const en = locale === 'en'
  const count = Number(n)
  if (!(count > 0))
    return [
      en ? 'None' : '没有',
      en ? 'Two computers of one account connect directly when they can reach each other' : '同一账号的两台电脑打得通时会直接相连',
    ]
  return [
    en ? `${num(count, locale)} ${count === 1 ? 'computer' : 'computers'}` : `${num(count, locale)} 台电脑`,
    en
      ? 'Connected to the device directly: their data does not pass through the relay and is not counted as traffic'
      : '它们和设备直接相连，数据不经过中继，不计入流量',
  ]
}

export interface Verdict {
  tone: Tone
  label: string
  text: string
  /** What to run to put it right, when there is something to run. */
  command?: string
}

type Judged = Pick<Service, 'state' | 'name' | 'device'>

const STATE_ZH: Record<string, (s: Judged, signin: string) => Verdict> = {
  ready: () => ({ tone: 'ok', label: '可以访问', text: '设备在线，目标程序能连上。' }),
  target_down: (s) => ({
    tone: 'err',
    label: '目标没有在运行',
    text: `设备在线，但连不上这个服务对应的程序。请在“${s.device.name}”上启动它。程序换了端口的话，在那台设备上运行：`,
    command: `whale service update ${s.name} --target 端口`,
  }),
  not_served: (s) => ({
    tone: 'warn',
    label: '设备没有接出它',
    text: `设备在线，但没有接上这个服务。刚恢复或刚重新登录时，一分钟内会自动接上。一直这样的话，是设备不知道该接到哪里，请在“${s.device.name}”上运行：`,
    command: `whale service update ${s.name} --target 端口`,
  }),
  device_offline: (s) => ({
    tone: 'off',
    label: '设备离线',
    text: `提供它的设备没有连上中继。请确认“${s.device.name}”已开机、没有睡眠、能上网，再在它上面运行：`,
    command: 'whale status',
  }),
  new: (s, signin) => ({
    tone: 'off',
    label: '没有机器登录',
    text: `“${s.device.name}”的密钥已被吊销，或者已经退出登录。服务和地址都留着，在那台机器上重新登录就会恢复：`,
    command: signin,
  }),
  no_slots: () => ({
    tone: 'warn',
    label: '暂时没有空闲连接',
    text: '设备在线。新的连接会排队等待，通常很快恢复；一直这样的话，请检查设备的网络。',
  }),
  paused: () => ({ tone: 'pause', label: '已暂停', text: '暂停期间不接受任何连接，地址保留不变。' }),
  quota: () => ({
    tone: 'err',
    label: '本月流量已用完',
    text: '账号这个月的流量额度已经用完，全部服务停止转发，下个月（按 UTC 计算）自动恢复。',
  }),
}

const STATE_EN: Record<string, (s: Judged, signin: string) => Verdict> = {
  ready: () => ({ tone: 'ok', label: 'Reachable', text: 'The device is online and the target program responds.' }),
  target_down: (s) => ({
    tone: 'err',
    label: 'Target unreachable',
    text: `The device is online, but the local target program is not responding. Start it on "${s.device.name}", or update the port there:`,
    command: `whale service update ${s.name} --target <port>`,
  }),
  not_served: (s) => ({
    tone: 'warn',
    label: 'Not exposed by device',
    text: `The device is online, but not currently serving this entry. After resuming or signing back in it usually reconnects within a minute. If this persists, set its target on "${s.device.name}":`,
    command: `whale service update ${s.name} --target <port>`,
  }),
  device_offline: (s) => ({
    tone: 'off',
    label: 'Device offline',
    text: `The device offering this service is not connected to the relay. Make sure "${s.device.name}" is awake and online, then run:`,
    command: 'whale status',
  }),
  new: (s, signin) => ({
    tone: 'off',
    label: 'Not signed in',
    text: `The key for "${s.device.name}" was revoked or signed out. Services and addresses are kept—sign in again on that machine to restore:`,
    command: signin,
  }),
  no_slots: () => ({
    tone: 'warn',
    label: 'No idle slots',
    text: 'The device is online. New connections are queued and usually recover shortly; if this persists, check the device network.',
  }),
  paused: () => ({
    tone: 'pause',
    label: 'Paused',
    text: 'No connections are accepted while paused. The address and settings are preserved.',
  }),
  quota: () => ({
    tone: 'err',
    label: 'Monthly quota reached',
    text: 'This account reached its monthly traffic quota. Forwarding resumes automatically next month (UTC).',
  }),
}

export function verdict(s: Judged, signin: string, locale: Locale = DEFAULT_LOCALE): Verdict {
  const table = locale === 'en' ? STATE_EN : STATE_ZH
  // Own properties only: a state is a word from outside.
  const known = Object.hasOwn(table, s.state) ? table[s.state] : undefined
  if (known) return known(s, signin)
  return locale === 'en'
    ? {
        tone: 'off',
        label: `Unknown state (${s.state})`,
        text: 'This page does not recognize the state reported by the hub. Try reloading.',
      }
    : { tone: 'off', label: `未知状态（${s.state}）`, text: '这个页面不认识门户返回的状态，请刷新页面。' }
}

/** Which devices of the account may connect to a private service. */
export function reach(
  s: Pick<Service, 'allow' | 'device'>,
  devices: Pick<Device, 'id' | 'name'>[],
  locale: Locale = DEFAULT_LOCALE,
): string {
  if (!s.allow.length) return locale === 'en' ? 'All devices in account' : '账号里的全部设备'
  const others = s.allow.filter((id) => id !== s.device.id)
  if (!others.length) return locale === 'en' ? 'No other devices allowed' : '其他设备都不能连接'
  const names = others.map((id) => devices.find((d) => d.id === id)?.name || id)
  return locale === 'en' ? 'Only ' + names.join(', ') : '只限 ' + names.join('、')
}

export interface Presence {
  tone: Tone
  label: string
  more: string
}

export function presence(
  d: Pick<Device, 'vacant' | 'online' | 'since' | 'seen'>,
  now: number,
  locale: Locale = DEFAULT_LOCALE,
): Presence {
  if (d.vacant)
    return locale === 'en'
      ? { tone: 'off', label: 'No machine signed in', more: 'Key revoked or signed out' }
      : { tone: 'off', label: '没有机器登录', more: '密钥已被吊销，或已经退出登录' }
  if (d.online)
    return locale === 'en'
      ? { tone: 'ok', label: 'Online', more: stamp(d.since) ? `Connected for ${span(elapsed(d.since, now), 'en')}` : '' }
      : { tone: 'ok', label: '在线', more: stamp(d.since) ? `已连接 ${span(elapsed(d.since, now), 'zh')}` : '' }
  const last = stamp(d.since) ? d.since : d.seen
  return locale === 'en'
    ? { tone: 'off', label: 'Offline', more: stamp(last) ? `Last seen: ${ago(last, now, 'en')}` : 'Never connected yet' }
    : { tone: 'off', label: '离线', more: stamp(last) ? `最后在线：${ago(last, now, 'zh')}` : '登记后还没有连接过' }
}

export interface Expiry {
  value: string
  more?: string
  tone?: Tone
}

export function expiry(d: Pick<Device, 'vacant' | 'expires'>, now: number, locale: Locale = DEFAULT_LOCALE): Expiry {
  const end = stamp(d.expires)
  if (d.vacant || !end) return { value: locale === 'en' ? 'No active certificate' : '没有有效证书' }
  const n = Math.floor((end - now) / 86400000)
  if (n < 0)
    return {
      value: day(end),
      more: locale === 'en' ? 'Expired. Renews automatically on next start' : '已过期。设备下次启动时会自动续期',
      tone: 'err',
    }
  if (n <= 7)
    return {
      value: day(end),
      more:
        locale === 'en'
          ? `${n ? `Expires in ${n} ${n === 1 ? 'day' : 'days'}` : 'Expires today'}. Renews automatically while online`
          : `${n ? n + ' 天后' : '今天'}到期。设备在线时会自动续期`,
      tone: 'warn',
    }
  return { value: day(end), more: locale === 'en' ? 'Renews automatically while online' : '在线时自动续期' }
}

export const SCOPE: Record<string, [name: string, note: string]> = {
  enroll: ['登录设备', '让一台机器成为你账号里的设备，不需要在浏览器里批准'],
  read: ['读取', '查看设备、服务和它们的地址，运行检查'],
  manage: ['管理', '改名、暂停、收紧、更换地址、吊销和移除设备与服务'],
}

const SCOPE_EN: Record<string, [name: string, note: string]> = {
  enroll: ['Enroll devices', 'Register a machine into your account without browser approval'],
  read: ['Read', 'View devices, services, addresses, and run end-to-end probes'],
  manage: ['Manage', 'Rename, pause, tighten, rotate addresses, revoke, and remove devices or services'],
}

export const scopesOf = (locale: Locale = DEFAULT_LOCALE): Record<string, [name: string, note: string]> =>
  locale === 'en' ? SCOPE_EN : SCOPE
