'use client'
// /link: a person decides whether a machine may sign in to their account.
import { useEffect, useRef, useState, type ReactNode } from 'react'
import { call, HubError, messageOf, now } from '@/lib/api'
import { reloadWhenRestored, useSearch } from '@/lib/browser'
import { stamp } from '@/lib/format'
import { above, same, tidy } from '@/lib/request'
import { signin } from '@/lib/routes'
import type { Me, Request } from '@/lib/types'

type State =
  | { at: 'reading' }
  | { at: 'signin' }
  | { at: 'expired'; why?: string }
  | { at: 'unreadable'; why: string }
  | { at: 'review'; request: Request; login: string; notice: string }
  | { at: 'approved'; name: string }
  | { at: 'refused' }

const CHANGED = '你查看期间，账号里的设备有了变化，批准的结果和刚才显示的不同了。请重新核对。'
const requestAt = (code: string) => '/api/v1/cli/request?code=' + encodeURIComponent(code)

/** This page says less about a request that got no answer than the consoles do. */
const reason = (e: unknown) =>
  e instanceof HubError && !e.status ? '连不上门户，请检查网络后重试。' : messageOf(e)

async function lookUp(code: string, notice = ''): Promise<State> {
  try {
    const request = await call<Request>('GET', requestAt(code))
    const me = await call<Me>('GET', '/api/v1/me')
    return { at: 'review', request, login: me.login, notice: above(request, notice) }
  } catch (e) {
    const status = e instanceof HubError ? e.status : 0
    if (status === 401) return { at: 'signin' }
    if (status === 404) return { at: 'expired', why: notice || messageOf(e) }
    return { at: 'unreadable', why: reason(e) }
  }
}

export function Approve() {
  const search = useSearch()
  useEffect(() => reloadWhenRestored(), [])
  if (search === null)
    return (
      <>
        <p role="status">正在读取…</p>
        <noscript>
          <p>批准设备需要启用 JavaScript。</p>
        </noscript>
      </>
    )
  const code = tidy(new URLSearchParams(search).get('code') || '')
  return code ? <Decision code={code} /> : <Ask />
}

/** One thing the page says. Its heading takes the focus: it is read out, and the next Tab starts from it. */
function Step({ title, focus = true, children }: { title: string; focus?: boolean; children?: ReactNode }) {
  const head = useRef<HTMLHeadingElement>(null)
  useEffect(() => {
    document.title = title + ' · 鲸桥'
    if (focus) head.current?.focus()
  }, [title, focus])
  return (
    <>
      <h1 tabIndex={-1} ref={head}>
        {title}
      </h1>
      {children}
    </>
  )
}

function Ask() {
  const [wrong, setWrong] = useState('')
  const input = useRef<HTMLInputElement>(null)
  useEffect(() => input.current?.focus(), [])
  return (
    <Step title="输入验证码" focus={false}>
      <p>
        在要登录的设备上运行 <code>whale login</code>，终端里会显示一个验证码。
      </p>
      <form
        noValidate
        onSubmit={(e) => {
          e.preventDefault()
          const code = tidy(input.current?.value ?? '')
          if (code.length === 9) return location.assign('/link?code=' + encodeURIComponent(code))
          setWrong('验证码是 8 位字母和数字，形如 ABCD-EFGH。')
          input.current?.focus()
        }}
      >
        <label className="field">
          验证码
          <input
            ref={input}
            name="code"
            placeholder="ABCD-EFGH"
            autoComplete="off"
            autoCapitalize="characters"
            spellCheck={false}
            maxLength={20}
            aria-describedby="err"
          />
        </label>
        <p className="wrong" role="alert" id="err">
          {wrong}
        </p>
        <div className="acts">
          <button className="primary">继续</button>
        </div>
      </form>
    </Step>
  )
}

function Decision({ code }: { code: string }) {
  const [state, setState] = useState<State>({ at: 'reading' })

  useEffect(() => {
    let here = true
    void lookUp(code).then((s) => here && setState(s))
    return () => {
      here = false
    }
  }, [code])
  const again = async (notice?: string) => {
    setState({ at: 'reading' })
    setState(await lookUp(code, notice))
  }

  switch (state.at) {
    case 'reading':
      return <Step key="reading" title="正在读取这次登录…" />
    case 'signin':
      return (
        <Step key="signin" title="先登录你的账号">
          <p>登录后会回到这里，你再决定是否批准这台设备。</p>
          <div className="acts">
            <a className="btn primary" href={signin('/link?code=' + encodeURIComponent(code))}>
              使用 GitHub 登录
            </a>
          </div>
        </Step>
      )
    case 'expired':
      return (
        <Step key="expired" title="这个验证码不能用了">
          <p role="alert">{state.why || '它已经过期。'}</p>
          <p className="dim">
            验证码 10 分钟内有效，只能处理一次。需要继续的话，在终端里重新运行 whale login。
          </p>
          <div className="acts">
            <a className="btn" href="/link">
              输入另一个验证码
            </a>
          </div>
        </Step>
      )
    case 'unreadable':
      return (
        <Step key="unreadable" title="暂时读取不到这次登录">
          <p role="alert">{state.why}</p>
          <div className="acts">
            <button type="button" className="primary" onClick={() => void again()}>
              重试
            </button>
          </div>
        </Step>
      )
    case 'approved':
      return (
        <Step key="approved" title="已批准，请回到终端">
          <p>{`“${state.name}”正在完成登录，稍后会出现在控制台里。这个页面可以关闭。`}</p>
          <div className="acts">
            <a className="btn" href="/app">
              打开控制台
            </a>
          </div>
        </Step>
      )
    case 'refused':
      return (
        <Step key="refused" title="已拒绝">
          <p>这台设备没有获得你账号的任何权限。这个页面可以关闭。</p>
        </Step>
      )
    case 'review':
      return (
        <Review
          key={state.request.code + state.notice + JSON.stringify(state.request.place)}
          {...state}
          become={setState}
          again={again}
        />
      )
  }
}

const Row = ({ k, more, children }: { k: string; more?: string; children: string }) => (
  <div>
    <dt>{k}</dt>
    <dd>
      {children || '没有提供'}
      {more && <small>{more}</small>}
    </dd>
  </div>
)

function Review({
  request: q,
  login,
  notice,
  become,
  again,
}: {
  request: Request
  login: string
  notice: string
  become: (next: State) => void
  again: (notice?: string) => Promise<void>
}) {
  const p = q.place
  const takes = !!p && p.kind !== 'new'
  const until = stamp(q.expires)
  const [sure, setSure] = useState(false)
  const [busy, setBusy] = useState(false)
  const [wrong, setWrong] = useState('')

  // The code runs out while the page is open.
  useEffect(() => {
    if (!until) return
    const timer = setTimeout(() => become({ at: 'expired' }), Math.max(0, until - now()))
    return () => clearTimeout(timer)
  }, [until, become])

  async function decide(allow: boolean) {
    setBusy(true)
    setWrong('')
    try {
      if (allow) {
        // What was agreed to is what the page showed. If it would turn out differently by now, it is shown again first.
        const latest = await call<Request>('GET', requestAt(q.code))
        if (!same(q, latest)) return become({ at: 'review', request: latest, login, notice: CHANGED })
      }
      // The hub is told which outcome this is an answer to, and refuses when it is no longer the one.
      await call('POST', '/api/v1/cli/approve', { code: q.code, allow, confirm: allow && takes, seen: allow ? p?.seen : undefined })
      become(allow && p ? { at: 'approved', name: p.name } : { at: 'refused' })
    } catch (e) {
      const { status, code } = e instanceof HubError ? e : { status: 0, code: '' }
      if (status === 401) become({ at: 'signin' })
      else if (status === 404) become({ at: 'expired', why: messageOf(e) })
      else if (status === 409) void again(code === 'confirm' || code === 'changed' ? CHANGED : messageOf(e))
      else {
        setWrong(reason(e))
        setBusy(false)
      }
    }
  }

  return (
    <Step title="要让这台设备登录你的账号吗？">
      {notice && (
        <div className="note warn" role="alert">
          {notice}
        </div>
      )}
      <div className="code">
        <small>验证码</small>
        <b>{q.code}</b>
        <small>必须和你终端里显示的完全一致</small>
      </div>
      <Outcome q={q} />
      <dl className="info">
        <Row k="你的账号">{login}</Row>
        <Row k="设备自称">{q.name}</Row>
        <Row k="系统">{q.platform}</Row>
        {q.version && <Row k="whale 版本">{q.version}</Row>}
        <Row
          k="请求来自"
          more={
            q.same_origin
              ? '和你现在的网络地址相同'
              : '和你现在的网络地址不同。你在远程机器上运行 whale login 时这是正常的，否则请拒绝。'
          }
        >
          {q.from}
        </Row>
        {until > 0 && (
          <Row k="有效期至">
            {new Date(until).toLocaleTimeString('zh-CN', { hour: '2-digit', minute: '2-digit' })}
          </Row>
        )}
      </dl>
      {p && (
        <p>
          批准后，这台设备能看到你账号里的设备和服务，能连接允许它访问的私有服务，也能提供自己的服务并决定谁可以访问。
        </p>
      )}
      <div className="note warn">
        <b>不是你自己发起的，请拒绝</b>
        只有你刚刚亲手运行了 whale login 才应该批准。别人发来的链接或验证码，一律拒绝。
      </div>
      {takes && (
        <label className="check">
          <input type="checkbox" checked={sure} disabled={busy} onChange={(e) => setSure(e.target.checked)} />
          <span>{p.kind === 'takeover' ? `我确认用这台机器取代“${p.name}”` : `我确认这台机器接替“${p.name}”`}</span>
        </label>
      )}
      <p className="wrong" role="alert">
        {wrong}
      </p>
      <div className="acts">
        <button type="button" disabled={busy} onClick={() => void decide(false)}>
          拒绝
        </button>
        {p ? (
          <button
            type="button"
            className={p.kind === 'takeover' ? 'danger' : 'primary'}
            disabled={busy || (takes && !sure)}
            onClick={() => void decide(true)}
          >
            {p.kind === 'takeover' ? '批准，替换原来的机器' : p.kind === 'fill' ? '批准，接替这个位置' : '批准，新增这台设备'}
          </button>
        ) : (
          <button type="button" disabled={busy} onClick={() => void again()}>
            处理好了，重新检查
          </button>
        )}
      </div>
    </Step>
  )
}

/** What approving would do, in a box of its own. */
function Outcome({ q }: { q: Request }) {
  const p = q.place
  if (!p)
    return (
      <div className="what" data-k="takeover">
        <h2>现在不能批准</h2>
        <p role="alert">{q.blocked}</p>
      </div>
    )
  if (p.kind === 'new')
    return (
      <div className="what" data-k="new">
        <h2>{`批准后，账号里新增一台设备“${p.name}”`}</h2>
        {p.name !== q.name && (
          <p>{`“${q.name}”这个名字已经被你的另一台设备使用，所以新设备叫“${p.name}”。如果它们是同一台，请拒绝，并在终端里运行 whale login --replace。`}</p>
        )}
        <p className="dim">现有的设备和服务不受影响。</p>
      </div>
    )
  const list = p.services ?? []
  return (
    <div className="what" data-k={p.kind}>
      {p.kind === 'fill' ? (
        <>
          <h2>{`批准后，这台机器成为你现有的设备“${p.name}”`}</h2>
          <p>这个位置现在没有机器登录：它原来的密钥已被吊销，或者已经退出登录。</p>
        </>
      ) : (
        <>
          <h2>{`批准后，这台机器取代你现有的设备“${p.name}”`}</h2>
          <p>{p.online ? '原来的那台机器此刻在线。它会立即断开，密钥失效。' : '原来的那台机器的密钥立即失效。'}</p>
        </>
      )}
      {list.length ? (
        <>
          <p>{`它会接手下面 ${list.length} 个服务，连同它们现有的地址：`}</p>
          <ul aria-label="会接手的服务">
            {list.map((s) => (
              <li key={s}>{s}</li>
            ))}
          </ul>
          <p className="dim">持有这些地址的人以后连到的就是这台机器。</p>
        </>
      ) : (
        <p>这个位置上没有服务。</p>
      )}
    </div>
  )
}
