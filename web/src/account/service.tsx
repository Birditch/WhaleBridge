'use client'
import { useRef, useState } from 'react'
import { flushSync } from 'react-dom'
import { now } from '@/lib/api'
import { useOrigin } from '@/lib/browser'
import { loginCommand } from '@/lib/commands'
import { ago, ms, num, size, stamp, time } from '@/lib/format'
import { direct, MODE, modeOf, offers, protoOf, reach, verdict, WIDTH } from '@/lib/meaning'
import { toDevice } from '@/lib/routes'
import { masked, ref, web } from '@/lib/safe'
import type { Mode, Service } from '@/lib/types'
import { Act, Back, Command, Fact, On, Pending, Stale, Title } from '@/hub/pieces'
import { copy, DEVICES, useDevices, useMe, useSlot } from '@/hub/store'
import { limit, narrow, pause, probe, readdress, removeService, renameService, resume } from './actions'
import { Home, Missing } from './devices'

function Connect({ s }: { s: Service }) {
  const command = `whale connect ${ref(s)}`
  return (
    <div>
      <h3>{s.mode === 'private' ? '从你的另一台设备连接' : '也可以从你的另一台设备连接'}</h3>
      <p className="dim">
        在登录了同一账号的设备上运行，本机会开出一个端口。用 --listen 127.0.0.1:端口 可以指定端口。
      </p>
      <Command text={command} />
      {s.proto === 'tcp' && (
        <>
          <p className="dim">如果它是 SSH，可以直接登录（把“用户名”换成你的）：</p>
          <Command text={`ssh -o ProxyCommand='${command} --stdio' 用户名@${s.name}`} />
        </>
      )}
    </div>
  )
}

function Access({ s }: { s: Service }) {
  const pre = useRef<HTMLPreElement>(null)
  const [shown, show] = useState(false)
  const address = s.address
  if (!address)
    return (
      <div className="card pad">
        <Connect s={s} />
      </div>
    )
  // A link address is a password: spelled out only when asked for.
  const secret = s.mode === 'link'
  const open = !secret || shown
  const page = web(address)
  return (
    <div className="card pad">
      <div className="cmd">
        <pre tabIndex={0} ref={pre} aria-label={open ? '地址' : '地址，密钥部分已隐藏'}>
          {open ? address : masked(address)}
        </pre>
        {secret && (
          <button type="button" aria-pressed={open} onClick={() => show(!open)}>
            {open ? '隐藏' : '显示'}
          </button>
        )}
        <button
          type="button"
          aria-label="复制地址"
          onClick={() => copy(address, '地址已复制', { reveal: () => flushSync(() => show(true)), pre: () => pre.current })}
        >
          复制
        </button>
      </div>
      <div className="line">
        <p className="dim">
          {secret
            ? '地址等同于密码：拿到它的人就能连上这个服务。请只交给信任的人，填进支持 WebSocket 的应用里。'
            : s.mode === 'login'
              ? '只有你自己能打开：在任何浏览器里打开它，用你的 GitHub 账号登录。别人用自己的账号登录会被拒绝。'
              : '任何人都能打开。这个服务自己必须有可靠的登录或鉴权。'}
        </p>
        {page && (
          <a className="btn" href={page} target="_blank" rel="noopener noreferrer">
            打开
          </a>
        )}
        <button type="button" className="risky" onClick={() => readdress(s, () => show(false))}>
          更换地址
        </button>
      </div>
      <p className="dim">
        {secret
          ? 'TLS 在中继处解开，应用需要自己验证连接者，敏感内容应由应用自己加密。'
          : 'HTTPS 到中继为止，中继会处理明文的网页请求，和普通反向代理一样。'}
      </p>
      <Connect s={s} />
    </div>
  )
}

function Range({ s }: { s: Service }) {
  const me = useMe()
  const devices = useDevices()
  const all = offers(s)
  const at = WIDTH.indexOf(s.mode)
  return (
    <>
      <ul className="card modes">
        {all.map((m) => {
          const mine = m === s.mode
          const wider = WIDTH.indexOf(m) > at
          const off = wider && s.proto === 'http' && !me.tunnel
          const [name, who] = modeOf(m)
          return (
            <li key={m} aria-current={mine ? 'true' : undefined}>
              <div>
                <h3>{name}</h3>
                <p>
                  {who}
                  {off && '。这个中继没有配置网页域名，不能使用'}
                </p>
              </div>
              {mine ? (
                <span className="tag">现在的方式</span>
              ) : (
                !wider &&
                m in MODE && (
                  <button type="button" aria-label={'收紧为' + name} onClick={() => narrow(s, m as Mode)}>
                    收紧为此
                  </button>
                )
              )}
              {wider && !off && <Command text={`whale service update ${s.name} --mode ${m}`} />}
            </li>
          )
        })}
      </ul>
      <p className="dim">
        {s.proto === 'tcp'
          ? 'TCP 服务目前只有私有这一种方式。'
          : at < WIDTH.indexOf(all.at(-1) ?? '')
            ? `放宽访问范围只能在“${s.device.name}”上运行上面的命令，控制台和 API 密钥只能收紧。`
            : '收紧之后，只有在提供它的设备上才能再放宽。'}
      </p>
      <div className="card rows">
        <div className="line">
          <div>
            <h3>可以连接的设备：{reach(s, devices)}</h3>
            <p>这份名单管的是用 whale connect 连接的设备。</p>
          </div>
          <button type="button" onClick={() => limit(s, devices)}>
            收紧名单
          </button>
        </div>
        {s.allow.length > 0 && (
          <div className="line">
            <div>
              <p>{`要允许更多设备，在“${s.device.name}”上运行，all 也可以换成逗号分隔的设备名：`}</p>
              <Command text={`whale service update ${s.name} --allow all`} />
            </div>
          </div>
        )}
      </div>
    </>
  )
}

function Running({ s }: { s: Service }) {
  const me = useMe()
  const { pool: p, probe: b, lastError: e, traffic } = s
  const [directly, directNote] = direct(s.direct)
  const [going, setGoing] = useState(false)
  const checked =
    b.state && stamp(b.at)
      ? ago(b.at, now()) + (b.state === 'ok' ? `，用时 ${ms(b.ms)}` : b.error ? '，' + b.error : '')
      : ''
  return (
    <div className="card pad">
      <dl className="kv">
        <Fact k="协议">{protoOf(s.proto)}</Fact>
        <Fact k="进行中的连接" more={`排队 ${num(p.waiting)}，最多同时 ${num(me.limits.streams)}`}>
          {num(p.active)}
        </Fact>
        <Fact k="空闲连接" more={p.unverified ? `另有 ${num(p.unverified)} 条待确认` : '预先建立，等待访问者'}>
          {num(p.idle)}
        </Fact>
        <Fact k="正在直连" more={directNote}>
          {directly}
        </Fact>
        <Fact k="累计连接">{num(traffic.streams)}</Fact>
        <Fact k="发往设备">{size(traffic.up)}</Fact>
        <Fact k="来自设备">{size(traffic.down)}</Fact>
        <Fact k="最近一次检查" more={checked}>
          {b.state === 'ok' ? '通过' : b.state === 'fail' ? '没有通过' : '还没有检查过'}
        </Fact>
        <Fact k="最近一次异常" more={e && time(e.at)}>
          {e ? e.text || e.code : '没有记录'}
        </Fact>
        <Fact k="添加于">{time(s.created)}</Fact>
        <Fact k="服务 ID">
          <code>{s.id}</code>
        </Fact>
      </dl>
      <div className="line">
        <p className="dim">端到端检查：中继经由设备真实连接一次目标程序，不发送任何业务数据。</p>
        <button
          type="button"
          disabled={going}
          onClick={async () => {
            setGoing(true)
            await probe(s)
            setGoing(false)
          }}
        >
          {going ? '正在检查…' : '检查一次'}
        </button>
      </div>
    </div>
  )
}

export function ServiceView({ id }: { id: string }) {
  const { data } = useSlot(DEVICES)
  const signin = loginCommand(useOrigin())
  const d = useDevices().find((d) => d.services.some((s) => s.id === id))
  const s = d?.services.find((s) => s.id === id)
  if (!d || !s)
    return (
      <div>
        <Home />
        {data ? <Missing what="这个服务" /> : <Pending path={DEVICES} />}
      </div>
    )
  const v = verdict(s, signin)
  return (
    <div>
      <Back href={toDevice(d.id)}>{d.name}</Back>
      <Title
        sub={<On tone={v.tone}>{v.label}</On>}
        acts={
          <>
            <button type="button" onClick={() => renameService(s)}>
              改名
            </button>
            {s.paused ? (
              <Act key="resume" className="primary" run={() => resume(s)}>
                恢复服务
              </Act>
            ) : (
              <button key="pause" type="button" onClick={() => pause(s)}>
                暂停
              </button>
            )}
          </>
        }
      >
        {s.name}
      </Title>
      <Stale paths={[DEVICES]} />
      <div className={'note' + (v.tone === 'err' || v.tone === 'warn' ? ' ' + v.tone : '')}>
        {v.text}
        {v.command && <Command text={v.command} />}
      </div>
      <section className="sect">
        <h2>怎么访问</h2>
        <Access s={s} />
      </section>
      <section className="sect">
        <h2>谁能访问</h2>
        <Range s={s} />
      </section>
      <section className="sect">
        <h2>运行情况</h2>
        <Running s={s} />
      </section>
      <section className="sect">
        <h2>删除</h2>
        <div className="card rows">
          <div className="line">
            <div>
              <h3>删除服务</h3>
              <p>地址永久失效，无法撤销。只想临时停用，请用“暂停”。</p>
            </div>
            <button type="button" className="risky" onClick={() => removeService(s)}>
              删除服务
            </button>
          </div>
        </div>
      </section>
    </div>
  )
}
