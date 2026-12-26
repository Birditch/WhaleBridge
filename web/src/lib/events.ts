// What happened to a device, in words. The hub writes a kind and a few words of its own, which are Chinese
// and the same ones every time: here they become a sentence for whoever reads it, in their language.
import { DEFAULT_LOCALE, type Locale } from './locale.ts'
import type { Tone } from './meaning.ts'

export interface Told {
  tone: Tone
  label: string
  text: string
  /** The hub's own words, where they say more precisely what the relay saw. The log of the relay has the same. */
  raw?: string
}

type Two = Record<Locale, string>

const KINDS: Record<string, { tone: Tone } & Two> = {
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

/** Why a computer went offline, by what the relay saw of it. */
const WHY: Record<string, Two> = {
  对端关闭了连接: { zh: '那台电脑上的鲸桥退出或者重启了。', en: 'WhaleBridge quit or restarted on that computer.' },
  对端不再应答: GONE,
  心跳应答超时: GONE,
  连接被重置: { zh: '连接被那台电脑或者中间的网络切断。', en: 'That computer, or the network in between, cut the connection.' },
  连接已被本端关闭: { zh: '中继主动断开了它。', en: 'The relay closed the connection.' },
  连接中断: { zh: '连接断了，看不出原因。', en: 'The connection broke, and nothing says why.' },
  中继停止或重新加载: { zh: '中继停止或者重新加载，不是那台电脑的问题。', en: 'The relay stopped or reloaded. That computer had no part in it.' },
  对端发来意外的控制字节: { zh: '它发来了看不懂的数据，中继断开了连接。', en: 'It sent something the relay could not make sense of, so the relay closed the connection.' },
}

/** Everything else the hub writes word for word. */
const KNOWN: Record<string, Two> = {
  新设备: { zh: '第一次登录，加入了账号。', en: 'Signed in for the first time and joined the account.' },
  '重新登录，回到原来的位置': { zh: '重新登录，服务和地址都还在。', en: 'Signed in again and kept its services and addresses.' },
  '新的登录接替了它，原来的密钥失效': { zh: '新的一次登录接替了它，原来的密钥失效。', en: 'A new sign-in took its place, and the old key stopped working.' },
  接替了还没断开的旧连接: { zh: '旧的连接还没断开，新的就连上了。', en: 'It connected again before the old connection had ended.' },
  在控制台里: { zh: '在控制台里操作的。', en: 'Done in the console.' },
  '用 API 密钥': { zh: '用 API 密钥操作的。', en: 'Done with an API key.' },
  由这台设备自己移除: { zh: '在那台电脑上操作的。', en: 'Done on that computer.' },
  这台设备自己退出了登录: { zh: '在那台电脑上退出了登录。', en: 'Signed out on that computer.' },
}

/** And what has a date or a number in it. */
const FORMS: [RegExp, (m: string, locale: Locale) => string][] = [
  [/^新的证书到 (\S+) 为止$/, (d, l) => (l === 'en' ? `The new certificate is good until ${d}.` : `新的证书到 ${d} 为止。`)],
  [
    /^变化太频繁，这一小时里另有 (\d+) 条没有逐条记下$/,
    (n, l) => (l === 'en' ? `Things changed too often: ${n} more in this hour are not listed one by one.` : `变化太频繁，这一小时里另有 ${n} 条没有逐条记下。`),
  ],
]

const own = <T>(table: Record<string, T>, key: string): T | undefined => (Object.hasOwn(table, key) ? table[key] : undefined)

/** A kind or words nobody foresaw are shown as they came: a newer hub may know more than this page. */
export function eventOf(kind: string, detail: string, locale: Locale = DEFAULT_LOCALE): Told {
  const k = own(KINDS, kind)
  const told: Told = { tone: k?.tone ?? 'off', label: k?.[locale] ?? kind, text: detail }
  if (kind === 'quota_used' || kind === 'quota_restored') {
    const used = kind === 'quota_used'
    const text = {
      zh: used ? `${detail} 的额度用完了，所有服务停止转发。` : '可以继续用了。',
      en: used ? `The allowance for ${detail} is used up, and all services stopped forwarding.` : 'Services forward again.',
    }
    return { ...told, text: text[locale] }
  }
  const why = kind === 'offline' ? own(WHY, detail) : undefined
  if (why) return { ...told, text: why[locale], raw: detail }
  const known = own(KNOWN, detail)
  if (known) return { ...told, text: known[locale] }
  for (const [form, say] of FORMS) {
    const m = form.exec(detail)
    if (m) return { ...told, text: say(m[1]!, locale) }
  }
  return told
}
