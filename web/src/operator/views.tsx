'use client'
import type { ReactNode } from 'react'
import { now } from '@/lib/api'
import { ago, day, ms, num, size, span, time } from '@/lib/format'
import { presence } from '@/lib/meaning'
import type { Device } from '@/lib/types'
import { Act, Blank, Fact, On, Pending, Points, Stale, Table, Title } from '@/hub/pieces'
import { ask, call, done, hasData, load, toast, useMe, useSlot } from '@/hub/store'
import { DID } from './audit'

export const OVERVIEW = '/api/v1/admin/overview'
export const USERS = '/api/v1/admin/users'
export const ALL = '/api/v1/devices?all=1'
export const AUDIT = '/api/v1/admin/audit?limit='

interface Overview {
  since: string
  devices: number
  routes: number
  routesOnline: number
  routesReady: number
  rttSecondsMean: number
  streamsActive: number
  streamsTotal: number
  bytesUp: number
  bytesDown: number
  slots: number
  limit: number
  waiting: number
  queueTimeoutsTotal: number
  setupsTotal: number
  setupSecondsTotal: number
  anomaliesTotal: number
  reconnectsTotal: number
  failoversTotal: number
  handshakesTotal: number
  handshakesResumed: number
  version: string
  go: string
  platform: string
  memoryBytes: number
  cpuSeconds: number
  openFiles: number
  fileLimit: number
  uptimeSeconds: number
}

interface User {
  id: number
  login: string
  name: string
  disabled: boolean
  devices: number
  services: number
  keys: number
  bytes: number
  created: string
  seen: string
}
interface Users {
  users: User[]
  period: string
  quota: number
}

const Waiting = ({ title, path }: { title: string; path: string }) => (
  <>
    <h1>{title}</h1>
    <Pending path={path} />
  </>
)

const Part = ({ title, children }: { title: string; children: ReactNode }) => (
  <section className="sect">
    <h2>{title}</h2>
    <div className="card pad">
      <dl className="kv">{children}</dl>
    </div>
  </section>
)

export function OverviewView() {
  const v = useSlot<Overview>(OVERVIEW).data
  if (!v) return <Waiting title="概览" path={OVERVIEW} />
  return (
    <>
      <Title sub={`中继进程自 ${time(v.since)} 起运行，累计数字从那时算起。`}>概览</Title>
      <Stale paths={[OVERVIEW]} />
      <Part title="设备与服务">
        <Fact k="在线设备">{num(v.devices)}</Fact>
        <Fact k="已连上的服务" more="分母是启动后出现过的服务">{`${num(v.routesOnline)} / ${num(v.routes)}`}</Fact>
        <Fact k="可以访问的服务">{num(v.routesReady)}</Fact>
        <Fact k="平均往返">{v.rttSecondsMean ? ms(v.rttSecondsMean * 1000) : '没有数据'}</Fact>
      </Part>
      <Part title="连接与流量">
        <Fact k="进行中的连接">{num(v.streamsActive)}</Fact>
        <Fact k="累计连接">{num(v.streamsTotal)}</Fact>
        <Fact k="发往设备">{size(v.bytesUp)}</Fact>
        <Fact k="来自设备">{size(v.bytesDown)}</Fact>
        <Fact k="设备连接占用">{`${num(v.slots)} / ${num(v.limit)}`}</Fact>
        <Fact k="排队的请求">{num(v.waiting)}</Fact>
        <Fact k="排队超时">{num(v.queueTimeoutsTotal)}</Fact>
        <Fact k="平均建立时间">{v.setupsTotal ? ms((v.setupSecondsTotal / v.setupsTotal) * 1000) : '没有数据'}</Fact>
      </Part>
      <Part title="稳定性">
        <Fact k="异常事件" more="详情见中继的日志">
          {num(v.anomaliesTotal)}
        </Fact>
        <Fact k="重连">{num(v.reconnectsTotal)}</Fact>
        <Fact k="换用备用连接">{num(v.failoversTotal)}</Fact>
        <Fact k="TLS 握手" more={`其中恢复会话 ${num(v.handshakesResumed)}`}>
          {num(v.handshakesTotal)}
        </Fact>
      </Part>
      <Part title="进程">
        <Fact k="版本" more={v.go}>
          {v.version}
        </Fact>
        <Fact k="系统">{v.platform}</Fact>
        <Fact k="内存">{size(v.memoryBytes)}</Fact>
        <Fact k="CPU 时间">{v.cpuSeconds ? `${num(Math.round(v.cpuSeconds))} 秒` : '没有数据'}</Fact>
        <Fact k="打开的文件">{v.openFiles ? `${num(v.openFiles)} / ${num(v.fileLimit)}` : '没有数据'}</Fact>
        <Fact k="运行时间">{span(v.uptimeSeconds)}</Fact>
      </Part>
    </>
  )
}

const setUser = (u: User, disabled: boolean) => async () => {
  await call('PATCH', USERS + '/' + encodeURIComponent(u.id), { disabled })
  await done(`${disabled ? '已停用' : '已恢复'} ${u.login}`, USERS)
}

const toggle = (u: User) =>
  u.disabled
    ? ask({
        title: `恢复用户 ${u.login}？`,
        body: <Points of={['可以重新登录网页，原来的 API 密钥恢复可用。', '设备会自动重新连接。']} />,
        yes: '恢复用户',
        tone: 'primary',
        submit: setUser(u, false),
      })
    : ask({
        title: `停用用户 ${u.login}？`,
        body: (
          <Points
            of={[
              '网页登录立即失效，API 密钥不能使用，也无法再登录。',
              `${u.devices} 台设备和 ${u.services} 个服务全部断开。`,
              '所有数据保留，可以随时恢复。',
            ]}
          />
        ),
        yes: '停用用户',
        tone: 'danger',
        submit: setUser(u, true),
      })

export function UsersView() {
  const me = useMe()
  const j = useSlot<Users>(USERS).data
  if (!j) return <Waiting title="用户" path={USERS} />
  return (
    <>
      <Title sub={`${num(j.users.length)} 个账号登录过这里。`}>用户</Title>
      <Stale paths={[USERS]} />
      <div className="card">
        <Table
          name="users"
          heads={['用户', '设备与服务', `${j.period} 流量`, '最近活动', '操作']}
          rows={j.users.map((u) => ({
            key: u.id,
            cells: [
              <>
                {u.login}
                <small>
                  {u.name !== u.login && u.name + ' · '}ID {u.id}
                </small>
                {u.disabled && <On tone="pause">已停用</On>}
              </>,
              <>
                {`${num(u.devices)} 台设备，${num(u.services)} 个服务`}
                <small>{`${num(u.keys)} 把密钥`}</small>
              </>,
              <>
                {size(u.bytes)}
                {j.quota > 0 && (
                  <small>{u.bytes >= j.quota ? <On tone="err">额度已用完</On> : `额度 ${size(j.quota)}`}</small>
                )}
              </>,
              <>
                {ago(u.seen, now())}
                <small>首次登录 {day(u.created)}</small>
              </>,
              u.id === me.id ? (
                <span className="dim">你自己</span>
              ) : (
                <button
                  type="button"
                  className={u.disabled ? undefined : 'risky'}
                  aria-label={(u.disabled ? '恢复用户 ' : '停用用户 ') + u.login}
                  onClick={() => toggle(u)}
                >
                  {u.disabled ? '恢复' : '停用'}
                </button>
              ),
            ],
          }))}
        />
      </div>
    </>
  )
}

export function DevicesView() {
  const devices = useSlot<{ devices: (Device & { owner: { login: string } })[] }>(ALL).data?.devices
  if (!devices) return <Waiting title="全部设备" path={ALL} />
  return (
    <>
      <Title sub={`${num(devices.length)} 台，只供查看。服务的地址不会显示给管理员。`}>全部设备</Title>
      <Stale paths={[ALL]} />
      {devices.length ? (
        <div className="card">
          <Table
            name="all"
            heads={['设备', '用户', '状态', '系统', '服务']}
            rows={devices.map((d) => {
              const p = presence(d, now())
              const ready = d.services.filter((s) => s.state === 'ready').length
              const open = d.services.filter((s) => s.mode === 'public').length
              return {
                key: d.id,
                cells: [
                  <>
                    {d.name}
                    <small className="mono">{d.id}</small>
                  </>,
                  d.owner.login,
                  <>
                    <On tone={p.tone}>{p.label}</On>
                    <small>{p.more}</small>
                  </>,
                  <>
                    {d.platform || '没有上报'}
                    {d.version && <small>whale {d.version}</small>}
                  </>,
                  d.services.length ? (
                    <>
                      {`${d.services.length} 个，${ready} 个可以访问`}
                      {open > 0 && <small>{`${open} 个公开`}</small>}
                    </>
                  ) : (
                    '没有'
                  ),
                ],
              }
            })}
          />
        </div>
      ) : (
        <Blank title="还没有设备" text="用户登录设备后会显示在这里。" />
      )}
    </>
  )
}

interface Entry {
  action: string
  user: number
  subject: string
  origin: string
  at: string
}
const MOST = 500

export function AuditView({ depth, deepen }: { depth: number; deepen: (depth: number) => void }) {
  const path = AUDIT + depth
  const entries = useSlot<{ entries: Entry[] }>(path).data?.entries
  const users = useSlot<Users>(USERS).data?.users
  if (!entries) return <Waiting title="操作记录" path={path} />
  const who = (id: number) => users?.find((u) => u.id === id)?.login || 'ID ' + id
  return (
    <>
      <Title sub={`最近 ${num(entries.length)} 条，保留 180 天。`}>操作记录</Title>
      <Stale paths={[path, USERS]} />
      {entries.length ? (
        <div className="card">
          <Table
            name="audit"
            heads={['操作', '用户', '对象', '来源 IP', '时间']}
            num={4}
            rows={entries.map((e, i) => ({
              key: i,
              cells: [
                Object.hasOwn(DID, e.action) ? DID[e.action] : <code>{e.action}</code>,
                who(e.user),
                <code key="on">{e.action.startsWith('user.') ? who(Number(e.subject)) : e.subject}</code>,
                <code key="from">{e.origin}</code>,
                time(e.at),
              ],
            }))}
          />
          {depth < MOST && entries.length === depth && (
            <div className="pad">
              <Act
                run={async () => {
                  await load(AUDIT + MOST)
                  if (hasData(AUDIT + MOST)) deepen(MOST)
                  else toast('没有读到更多记录，请重试。')
                }}
              >
                显示最近 500 条
              </Act>
            </div>
          )}
        </div>
      ) : (
        <Blank title="还没有记录" text="登录、添加设备等操作会记录在这里。" />
      )}
    </>
  )
}
