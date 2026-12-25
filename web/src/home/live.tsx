'use client'
// The parts of the front page that depend on this hub or on this browser.
import { useRef, useState, useEffect } from 'react'
import { useOrigin, useSearch } from '@/lib/browser'
import { num, size, stamp } from '@/lib/format'
import { signin } from '@/lib/routes'
import { STEPS } from './content'
import { useSummary } from './summary'

const SAID: Record<string, [title: string, text: string]> = {
  denied: ['这个 GitHub 账号不能登录这里', '它不在这个门户允许的名单里，或者已被停用。请联系门户的管理员。'],
  failed: ['登录没有完成', '和 GitHub 之间的登录中断或超时了，请重新登录。'],
  unavailable: ['这个门户还没有开通登录', '管理员还没有配置 GitHub 登录。'],
}

function useNotice(): string {
  const { data } = useSummary()
  const search = useSearch()
  if (data?.signedIn) return ''
  if (data && !data.login) return 'unavailable'
  const why = new URLSearchParams(search ?? '').get('login') ?? ''
  return Object.hasOwn(SAID, why) ? why : ''
}

export function Notice() {
  const said = SAID[useNotice()]
  return (
    said && (
      <div className="note warn" id="login" role="alert">
        <b>{said[0]}</b>
        <span>{said[1]}</span>
      </div>
    )
  )
}

export function Enter() {
  const { data } = useSummary()
  const closed = useNotice() === 'unavailable'
  if (closed) return null
  if (data?.signedIn)
    return (
      <a className="btn primary" href="/app">
        <span>打开控制台</span>
      </a>
    )
  return (
    <a className="btn primary" href={signin('/app')}>
      <svg viewBox="0 0 16 16" fill="currentColor" aria-hidden="true">
        <path d="M8 0C3.58 0 0 3.58 0 8c0 3.54 2.29 6.53 5.47 7.59.4.07.55-.17.55-.38 0-.19-.01-.82-.01-1.49-2.01.37-2.53-.49-2.69-.94-.09-.23-.48-.94-.82-1.13-.28-.15-.68-.52-.01-.53.63-.01 1.08.58 1.23.82.72 1.21 1.87.87 2.33.66.07-.52.28-.87.51-1.07-1.78-.2-3.64-.89-3.64-3.95 0-.87.31-1.59.82-2.15-.08-.2-.36-1.02.08-2.12 0 0 .67-.21 2.2.82.64-.18 1.32-.27 2-.27s1.36.09 2 .27c1.53-1.04 2.2-.82 2.2-.82.44 1.1.16 1.92.08 2.12.51.56.82 1.27.82 2.15 0 3.07-1.87 3.75-3.65 3.95.29.25.54.73.54 1.48 0 1.07-.01 1.93-.01 2.2 0 .21.15.46.55.38A8.01 8.01 0 0 0 16 8c0-4.42-3.58-8-8-8" />
      </svg>
      <span>使用 GitHub 登录</span>
    </a>
  )
}

export function Invite() {
  const { data } = useSummary()
  return (
    data?.signup === 'invite' &&
    !data.signedIn && (
      <p id="invite" className="dim">
        这个门户目前只对受邀的 GitHub 账号开放。
      </p>
    )
  )
}

export function NoWeb() {
  const { data } = useSummary()
  return (
    data &&
    !data.web && (
      <p className="note" id="noweb">
        这个中继没有配置网页服务的域名，所以这里暂时不能使用“登录后访问”和“公开”。
      </p>
    )
  )
}

export function Steps() {
  const origin = useOrigin()
  const [said, say] = useState('')
  return (
    <>
      <ol className="steps">
        {STEPS.map((s) => (
          <li key={s.title}>
            <h3>{s.title}</h3>
            <Command text={origin && s.command(origin)} label={s.copies} say={say} />
            <p>{s.note}</p>
          </li>
        ))}
      </ol>
      <p className="sr" role="status">
        {said}
      </p>
    </>
  )
}

function Command({ text, label, say }: { text: string; label: string; say: (text: string) => void }) {
  const pre = useRef<HTMLPreElement>(null)
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined)
  const [word, setWord] = useState('复制')
  useEffect(() => () => clearTimeout(timer.current), [])
  async function copy() {
    try {
      await navigator.clipboard.writeText(text)
      setWord('已复制')
      say('命令已复制')
    } catch {
      if (pre.current) getSelection()?.selectAllChildren(pre.current)
      setWord('已选中')
      say('浏览器不允许自动复制，命令已选中，请手动复制')
    }
    clearTimeout(timer.current)
    timer.current = setTimeout(() => {
      setWord('复制')
      say('')
    }, 3000)
  }
  return (
    <div className="cmd">
      <pre tabIndex={0} ref={pre}>
        {text}
      </pre>
      <button type="button" aria-label={label} onClick={copy}>
        {word}
      </button>
    </div>
  )
}

export function Figures() {
  const { data: j, failed } = useSummary()
  const rows: [string, string][] = j
    ? [
        ['在线设备', `${num(j.devicesOnline)} / ${num(j.devices)}`],
        ['可以访问的服务', `${num(j.servicesReady)} / ${num(j.services)}`],
        ['进行中的连接', num(j.streamsActive)],
        ['累计连接', num(j.streamsTotal)],
        ['累计转发', size(j.bytesTotal)],
        ['启用日期', stamp(j.since) ? new Date(j.since).toLocaleDateString('zh-CN') : '未知'],
        ['版本', j.version],
      ]
    : []
  if (j?.region) rows.push(['所在地区', j.region])
  return (
    <>
      <p className="lead" role="status">
        {failed
          ? j
            ? '刚才没有读到最新数据，下面是上一次的数字，稍后自动重试。'
            : '暂时读取不到，稍后自动重试。'
          : j
            ? '只有合计数字，不包含任何账号、设备或服务的信息。每 30 秒更新。'
            : '正在读取…'}
      </p>
      {j && (
        <dl className="card nums">
          {rows.map(([k, v]) => (
            <div key={k}>
              <dt>{k}</dt>
              <dd>{v}</dd>
            </div>
          ))}
        </dl>
      )}
    </>
  )
}

export const Version = () => useSummary().data?.version ?? ''

export function Source() {
  const repo = useSummary().data?.repo ?? ''
  return (
    <a
      href={/^https:\/\//.test(repo) ? repo : 'https://github.com/Birditch/WhaleBridge'}
      target="_blank"
      rel="noopener noreferrer"
    >
      源代码
    </a>
  )
}
