// What the hub's answers mean to a person: states, access modes, who may connect.
import { ago, day, elapsed, num, span, stamp } from './format.ts'
import type { Device, Mode, Service } from './types.ts'

export type Tone = 'ok' | 'warn' | 'err' | 'off' | 'pause'

export const MODE: Record<Mode, [name: string, who: string]> = {
  private: ['私有', '你账号里的设备，用 whale connect 连接'],
  login: ['登录后访问', '只有你自己，打开时用你的 GitHub 账号登录'],
  link: ['凭地址访问', '拿到地址的任何人'],
  public: ['公开', '任何人'],
}
export const modeOf = (mode: string): [string, string] => MODE[mode as Mode] ?? [mode, '']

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
export const direct = (n: number | undefined): [count: string, note: string] =>
  Number(n) > 0
    ? [`${num(Number(n))} 台电脑`, '它们和设备直接相连，数据不经过中继，不计入流量']
    : ['没有', '同一账号的两台电脑打得通时会直接相连']

export interface Verdict {
  tone: Tone
  label: string
  text: string
  /** What to run to put it right, when there is something to run. */
  command?: string
}

type Judged = Pick<Service, 'state' | 'name' | 'device'>

const STATE: Record<string, (s: Judged, signin: string) => Verdict> = {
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

export function verdict(s: Judged, signin: string): Verdict {
  // Own properties only: a state is a word from outside.
  const known = Object.hasOwn(STATE, s.state) ? STATE[s.state] : undefined
  return known
    ? known(s, signin)
    : { tone: 'off', label: `未知状态（${s.state}）`, text: '这个页面不认识门户返回的状态，请刷新页面。' }
}

/** Which devices of the account may connect to a private service. */
export function reach(s: Pick<Service, 'allow' | 'device'>, devices: Pick<Device, 'id' | 'name'>[]): string {
  if (!s.allow.length) return '账号里的全部设备'
  const others = s.allow.filter((id) => id !== s.device.id)
  return others.length
    ? '只限 ' + others.map((id) => devices.find((d) => d.id === id)?.name || id).join('、')
    : '其他设备都不能连接'
}

export interface Presence {
  tone: Tone
  label: string
  more: string
}

export function presence(d: Pick<Device, 'vacant' | 'online' | 'since' | 'seen'>, now: number): Presence {
  if (d.vacant) return { tone: 'off', label: '没有机器登录', more: '密钥已被吊销，或已经退出登录' }
  if (d.online)
    return { tone: 'ok', label: '在线', more: stamp(d.since) ? `已连接 ${span(elapsed(d.since, now))}` : '' }
  const last = stamp(d.since) ? d.since : d.seen
  return { tone: 'off', label: '离线', more: stamp(last) ? `最后在线：${ago(last, now)}` : '登记后还没有连接过' }
}

export interface Expiry {
  value: string
  more?: string
  tone?: Tone
}

export function expiry(d: Pick<Device, 'vacant' | 'expires'>, now: number): Expiry {
  const end = stamp(d.expires)
  if (d.vacant || !end) return { value: '没有有效证书' }
  const n = Math.floor((end - now) / 86400000)
  if (n < 0) return { value: day(end), more: '已过期。设备下次启动时会自动续期', tone: 'err' }
  if (n <= 7) return { value: day(end), more: `${n ? n + ' 天后' : '今天'}到期。设备在线时会自动续期`, tone: 'warn' }
  return { value: day(end), more: '在线时自动续期' }
}

export const SCOPE: Record<string, [name: string, note: string]> = {
  enroll: ['登录设备', '让一台机器成为你账号里的设备，不需要在浏览器里批准'],
  read: ['读取', '查看设备、服务和它们的地址，运行检查'],
  manage: ['管理', '改名、暂停、收紧、更换地址、吊销和移除设备与服务'],
}
