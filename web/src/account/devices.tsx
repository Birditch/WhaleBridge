'use client'
import { now } from '@/lib/api'
import { useOrigin } from '@/lib/browser'
import { ADD, installCommand, loginCommand } from '@/lib/commands'
import { ms, num, size, time } from '@/lib/format'
import { expiry, modeOf, presence, protoOf, reach, verdict } from '@/lib/meaning'
import { toDevice, toService } from '@/lib/routes'
import { web } from '@/lib/safe'
import type { Device, Service } from '@/lib/types'
import { Back, Blank, Command, Fact, On, Pending, Stale, Table, Title } from '@/hub/pieces'
import { copy, DEVICES, useDevices, useMe, useSlot } from '@/hub/store'
import { removeDevice, renameDevice, revokeDevice } from './actions'

export const Home = () => <Back href="#/">设备与服务</Back>

export const Missing = ({ what }: { what: string }) => (
  <Blank title={'找不到' + what} text="它可能已被移除，或者不属于你的账号。">
    <a className="btn" href="#/">
      返回设备与服务
    </a>
  </Blank>
)

function Usage() {
  const { usage: u, limits: l } = useMe()
  const q = l.quota
  return (
    <dl className="card use">
      <div>
        <dt>设备</dt>
        <dd>{`${num(u.devices)} / ${num(l.devices)}`}</dd>
      </div>
      <div>
        <dt>服务</dt>
        <dd>
          {num(u.services)}
          <small>{`每台设备最多 ${num(l.services)} 个`}</small>
        </dd>
      </div>
      <div>
        <dt>{u.period} 流量</dt>
        <dd>
          {q ? `${size(u.bytes)} / ${size(q)}` : size(u.bytes)}
          {q > 0 && (
            <meter
              min={0}
              max={q}
              low={q * 0.8}
              high={q * 0.95}
              optimum={0}
              value={Math.min(u.bytes, q)}
              aria-label="本月流量用量"
            />
          )}
          <small>{q ? '收发合计，每月按 UTC 重新计算' : '收发合计，没有额度限制'}</small>
        </dd>
      </div>
    </dl>
  )
}

function Spent() {
  const { limits, usage } = useMe()
  return (
    limits.quota > 0 &&
    usage.bytes >= limits.quota && (
      <div className="note err">
        <b>本月的流量额度已经用完</b>
        全部服务停止转发，下个月（按 UTC 计算）自动恢复。设备的登录不受影响。
      </div>
    )
  )
}

function Where({ s }: { s: Service }) {
  const open = web(s.address)
  if (open)
    return (
      <a href={open} target="_blank" rel="noopener noreferrer">
        {open.replace(/^https?:\/\//, '')}
      </a>
    )
  const secret = s.address
  if (secret)
    return (
      <button
        type="button"
        className="link"
        aria-label={`复制 ${s.name} 的地址`}
        onClick={() => copy(secret, '地址已复制。它等同于密码，请只交给信任的人')}
      >
        复制地址
      </button>
    )
  return <span className="dim">没有对外地址</span>
}

function Services({ of }: { of: Service[] }) {
  const devices = useDevices()
  const signin = loginCommand(useOrigin())
  return (
    <Table
      name="svc"
      heads={['服务', '状态', '谁能访问', '地址', '流量']}
      num={4}
      rows={of.map((s) => {
        const v = verdict(s, signin)
        const [mode, who] = modeOf(s.mode)
        return {
          key: s.id,
          cells: [
            <>
              <a href={toService(s.id)}>{s.name}</a>
              <small>{protoOf(s.proto)}</small>
            </>,
            <On key="on" tone={v.tone}>
              {v.label}
            </On>,
            <>
              {mode}
              <small>{s.mode === 'private' ? reach(s, devices) : who}</small>
            </>,
            <Where key="where" s={s} />,
            <>
              {size(s.traffic.up + s.traffic.down)}
              <small>{`${num(s.traffic.streams)} 次连接` + (Number(s.direct) > 0 ? `，${num(Number(s.direct))} 台直连` : '')}</small>
            </>,
          ],
        }
      })}
    />
  )
}

const Adding = ({ d }: { d: Device }) => (
  <details>
    <summary>添加服务</summary>
    <p>{`添加服务只能在“${d.name}”上操作，控制台不能替它打开入口。在那台设备的终端里运行，例如：`}</p>
    {ADD.map((c) => (
      <Command key={c} text={c} />
    ))}
    <p>
      三条分别接出 SSH、3000 端口的网页、5432 端口的 TCP 服务。<code>whale service templates</code> 列出全部模板。
    </p>
  </details>
)

const Offered = ({ d }: { d: Device }) => (
  <>
    {d.services.length ? <Services of={d.services} /> : <p className="none dim">还没有服务。</p>}
    {!d.vacant && <Adding d={d} />}
  </>
)

function DeviceCard({ d }: { d: Device }) {
  const p = presence(d, now())
  return (
    <section className="card dev">
      <div className="top">
        <h2>
          <a href={toDevice(d.id)}>{d.name}</a>
        </h2>
        <On tone={p.tone}>{p.label}</On>
        <small>{[p.more, d.platform, d.version && 'whale ' + d.version].filter(Boolean).join(' · ')}</small>
        <a className="btn" href={toDevice(d.id)} aria-label={'管理设备 ' + d.name}>
          管理
        </a>
      </div>
      <Offered d={d} />
    </section>
  )
}

function Steps() {
  const origin = useOrigin()
  const { relay } = useMe()
  return (
    <ol className="steps">
      <li>
        <h3>安装 whale</h3>
        <p>在提供服务的那台设备上打开终端（macOS 或 Linux），不需要管理员权限。</p>
        <Command text={installCommand(origin)} />
        <p>
          Windows 请下载 <a href="/dl/whalebridge-windows-amd64.exe">amd64</a> 或{' '}
          <a href="/dl/whalebridge-windows-arm64.exe">arm64</a> 程序。
        </p>
      </li>
      <li>
        <h3>登录这台设备</h3>
        <p>新开一个终端运行，在浏览器里核对验证码并批准。</p>
        <Command text={loginCommand(origin)} />
        <p>{`设备需要能向外连接 ${relay}（TCP）。`}</p>
      </li>
      <li>
        <h3>接出一个服务</h3>
        <p>选一条符合你情况的，或者用自己的端口：</p>
        {ADD.map((c) => (
          <Command key={c} text={c} />
        ))}
        <p>
          也可以把第 2、3 步合成一条，例如 <code>whale up web 3000</code>。
        </p>
      </li>
    </ol>
  )
}

export function ListView() {
  const { data } = useSlot(DEVICES)
  const devices = useDevices()
  if (!data)
    return (
      <div>
        <Title>设备与服务</Title>
        <Pending path={DEVICES} />
      </div>
    )
  return (
    <div>
      <Title>设备与服务</Title>
      <Stale paths={[DEVICES]} />
      <Spent />
      {devices.length ? (
        <>
          <Usage />
          {devices.map((d) => (
            <DeviceCard key={d.id} d={d} />
          ))}
          <details className="card pad">
            <summary>添加另一台设备</summary>
            <Steps />
          </details>
        </>
      ) : (
        <div className="card pad">
          <h2>添加第一台设备</h2>
          <p>完成下面三步，设备和服务会自动出现在这里。</p>
          <Steps />
        </div>
      )}
    </div>
  )
}

export function DeviceView({ id }: { id: string }) {
  const { data } = useSlot(DEVICES)
  const d = useDevices().find((d) => d.id === id)
  const signin = loginCommand(useOrigin())
  if (!d)
    return (
      <div>
        <Home />
        {data ? <Missing what="这台设备" /> : <Pending path={DEVICES} />}
      </div>
    )
  const p = presence(d, now())
  const end = expiry(d, now())
  return (
    <div>
      <Home />
      <Title
        sub={<On tone={p.tone}>{p.label}</On>}
        acts={
          <button type="button" onClick={() => renameDevice(d)}>
            改名
          </button>
        }
      >
        {d.name}
      </Title>
      <Stale paths={[DEVICES]} />
      <Spent />
      {d.vacant && (
        <div className="note warn">
          <b>这个位置现在没有机器登录</b>
          服务和地址都留着。在原来的机器上重新登录，或者在另一台机器上用同样的名字登录并批准接替。
          <Command text={signin} />
        </div>
      )}
      <div className="card pad">
        <dl className="kv">
          <Fact k="状态" more={p.more}>
            {p.label}
          </Fact>
          <Fact k="系统">{d.platform || '没有上报'}</Fact>
          <Fact k="whale 版本">{d.version || '没有上报'}</Fact>
          <Fact k="到中继的往返">{d.rttMs == null ? '没有数据' : ms(d.rttMs)}</Fact>
          <Fact k="加入账号">{time(d.created)}</Fact>
          <Fact k="证书到期" more={end.more} tone={end.tone}>
            {end.value}
          </Fact>
          <Fact k="设备 ID">
            <code>{d.id}</code>
          </Fact>
        </dl>
      </div>
      <section className="sect">
        <h2>服务</h2>
        <div className="card dev">
          <Offered d={d} />
        </div>
      </section>
      <section className="sect">
        <h2>停用这台设备</h2>
        <div className="card rows">
          {!d.vacant && (
            <div className="line">
              <div>
                <h3>吊销密钥</h3>
                <p>设备立即断开。位置、服务和地址保留，重新登录后恢复。设备丢失时先做这一步。</p>
              </div>
              <button type="button" className="risky" onClick={() => revokeDevice(d)}>
                吊销密钥
              </button>
            </div>
          )}
          <div className="line">
            <div>
              <h3>移除设备</h3>
              <p>连同它的全部服务和地址一起删除，无法撤销。</p>
            </div>
            <button type="button" className="risky" onClick={() => removeDevice(d)}>
              移除设备
            </button>
          </div>
        </div>
      </section>
    </div>
  )
}
