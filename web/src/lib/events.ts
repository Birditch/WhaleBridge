// What happened to a device, in words: a code and the values it names, listed in docs/operations.md, become
// a sentence for whoever reads it. The hub's own sentence only stands in for a code this page does not know.
import { day } from './format.ts'
import { DEFAULT_LOCALE, type Locale } from './locale.ts'
import type { Tone } from './meaning.ts'
import type { Happening } from './types.ts'

export interface Told {
  tone: Tone
  label: string
  text: string
  /** The hub's own words, where they say more precisely what the relay saw. The manual and the log of the relay have the same. */
  raw?: string
}

const KINDS: Record<string, { tone: Tone } & Record<Locale, string>> = {
  enrolled: { tone: 'ok', zh: '登录', en: 'Signed in' },
  replaced: { tone: 'warn', zh: '被接替', en: 'Replaced' },
  online: { tone: 'ok', zh: '上线', en: 'Online' },
  offline: { tone: 'off', zh: '离线', en: 'Offline' },
  version: { tone: 'off', zh: '换了版本', en: 'New version' },
  renewed: { tone: 'off', zh: '证书续期', en: 'Certificate renewed' },
  address: { tone: 'off', zh: '换了来源 IP', en: 'New source IP' },
  revoked: { tone: 'err', zh: '密钥被吊销', en: 'Key revoked' },
  removed: { tone: 'err', zh: '被移除', en: 'Removed' },
  dropped: { tone: 'warn', zh: '记不下了', en: 'Not all listed' },
  quota_used: { tone: 'err', zh: '流量用完', en: 'Out of traffic' },
  quota_restored: { tone: 'ok', zh: '流量恢复', en: 'Traffic restored' },
}

const GONE = {
  zh: '线路断了，它没有任何回应。多半是没有网络、休眠了，或者换了网络。',
  en: 'The line went dead and nothing came back. Most likely it had no network, went to sleep, or changed networks.',
}
const CONSOLE = { zh: '在控制台里操作的。', en: 'Done in the console.' }
const KEY = { zh: '用 API 密钥操作的。', en: 'Done with an API key.' }

/** A sentence for each code. {name} stands for an argument; one that is a time is shown as its day. */
const WORDS: Record<string, Record<Locale, string>> = {
  'enrolled.new': { zh: '第一次登录，加入了账号。', en: 'Signed in for the first time and joined the account.' },
  'enrolled.back': { zh: '重新登录，服务和地址都还在。', en: 'Signed in again and kept its services and addresses.' },
  replaced: { zh: '新的一次登录接替了它，原来的密钥失效。', en: 'A new sign-in took its place, and the old key stopped working.' },
  online: { zh: '', en: '' },
  'online.reconnected': { zh: '旧的连接还没断开，新的就连上了。', en: 'It connected again before the old connection had ended.' },
  'offline.closed': { zh: '那台电脑上的鲸桥退出或者重启了。', en: 'WhaleBridge quit or restarted on that computer.' },
  'offline.silent': GONE,
  'offline.timeout': GONE,
  'offline.reset': { zh: '连接被那台电脑或者中间的网络切断。', en: 'That computer, or the network in between, cut the connection.' },
  'offline.cut': {
    zh: '门户断开了它，比如密钥被吊销，或者账号被停用。',
    en: 'The hub closed the connection, for example because the key was revoked or the account disabled.',
  },
  'offline.relay': { zh: '中继停止或者重新加载，不是那台电脑的问题。', en: 'The relay stopped or reloaded. That computer had no part in it.' },
  'offline.garbled': {
    zh: '它发来了看不懂的数据，中继断开了连接。',
    en: 'It sent something the relay could not make sense of, so the relay closed the connection.',
  },
  'offline.broken': { zh: '连接断了，看不出原因。', en: 'The connection broke, and nothing says why.' },
  version: { zh: '{from} → {to}', en: '{from} → {to}' },
  address: { zh: '{from} → {to}', en: '{from} → {to}' },
  renewed: { zh: '新的证书到 {until} 为止。', en: 'The new certificate is good until {until}.' },
  'revoked.console': CONSOLE,
  'revoked.key': KEY,
  'revoked.device': { zh: '在那台电脑上退出了登录。', en: 'Signed out on that computer.' },
  'removed.console': CONSOLE,
  'removed.key': KEY,
  'removed.device': { zh: '在那台电脑上操作的。', en: 'Done on that computer.' },
  quota_used: { zh: '{period} 的额度用完了，所有服务停止转发。', en: 'The allowance for {period} is used up, and all services stopped forwarding.' },
  quota_restored: { zh: '可以继续用了。', en: 'Services forward again.' },
  dropped: {
    zh: '变化太频繁，这一小时里另有 {count} 条没有逐条记下。',
    en: 'Things changed too often: {count} more in this hour are not listed one by one.',
  },
}

const own = <T>(table: Record<string, T>, key: string): T | undefined => (Object.hasOwn(table, key) ? table[key] : undefined)

/** The sentence with its values in place, or nothing when one of them did not come. */
function filled(words: string, args: Record<string, unknown>): string | null {
  let whole = true
  const text = words.replace(/\{(\w+)\}/g, (_, name: string) => {
    const v = own(args, name)
    if (typeof v !== 'string' && typeof v !== 'number') whole = false
    return typeof v === 'string' && /^\d{4}-\d\d-\d\dT/.test(v) ? day(v) : String(v)
  })
  return whole ? text : null
}

/** A kind or a code nobody foresaw is shown as it came: a newer hub may know more than this page. */
export function eventOf(e: Pick<Happening, 'kind' | 'code' | 'args' | 'detail'>, locale: Locale = DEFAULT_LOCALE): Told {
  const k = own(KINDS, e.kind)
  const words = own(WORDS, e.code)
  const text = words ? filled(words[locale], e.args) : null
  return {
    tone: k?.tone ?? 'off',
    label: k?.[locale] ?? e.kind,
    text: text ?? e.detail,
    ...(text !== null && e.kind === 'offline' && e.detail ? { raw: e.detail } : {}),
  }
}
