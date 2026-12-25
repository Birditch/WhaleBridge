'use client'
import { now } from '@/lib/api'
import { loginCommand } from '@/lib/commands'
import { ago, num, span, stamp, time } from '@/lib/format'
import { SCOPE } from '@/lib/meaning'
import type { Key } from '@/lib/types'
import { Blank, Command, Field, On, Pending, Points, Stale, Table, Title, typed } from '@/hub/pieces'
import { ask, call, dismiss, done, load, useMe, useSlot } from '@/hub/store'

export const KEYS = '/api/v1/keys'

const TTL: [seconds: number, text: string][] = [
  [3600, '1 小时'],
  [86400, '1 天'],
  [604800, '7 天'],
  [2592000, '30 天'],
  [0, '不过期'],
]

/** The key is in this dialog and nowhere else: closing it is the end of the plain text. */
const Secret = ({ text, enrols }: { text: string; enrols: boolean }) => (
  <div>
    <h2 id="dlgT">密钥已创建</h2>
    <div className="note warn">
      <b>现在就保存，关闭后无法再次查看</b>
      它等同于这个账号的部分权限。不要写进代码仓库，也不要发到公开的地方。
    </div>
    <Command text={text} label="密钥" focus />
    {enrols ? (
      <p className="dim">
        在脚本里登录设备：把密钥放进环境变量 WHALE_KEY，再运行 <code>{loginCommand(location.origin)}</code>。
      </p>
    ) : (
      <p className="dim">
        调用 API 时放进请求头：<code>Authorization: Bearer 密钥</code>。
      </p>
    )}
    <div className="foot">
      <button type="button" className="primary" onClick={() => dismiss()}>
        我已保存，关闭
      </button>
    </div>
  </div>
)

const createKey = () =>
  ask({
    title: '创建 API 密钥',
    body: (
      <>
        <Field label="名称" note="方便以后辨认用途。" />
        <fieldset className="f">
          <legend>权限</legend>
          {Object.entries(SCOPE).map(([k, [name, note]]) => (
            <label className="check" key={k}>
              <input type="checkbox" name="scope" value={k} defaultChecked={k === 'enroll'} />
              <span>
                {`${name}（${k}）`}
                <small>{note}</small>
              </span>
            </label>
          ))}
          <small>任何密钥都不能放宽服务的访问范围，也不能管理密钥。</small>
        </fieldset>
        <label className="f">
          有效期
          <small>到期后密钥失效，用它登录的设备不受影响。</small>
          <select name="ttl" defaultValue={86400}>
            {TTL.map(([seconds, text]) => (
              <option key={seconds} value={seconds}>
                {text}
              </option>
            ))}
          </select>
        </label>
      </>
    ),
    yes: '创建',
    tone: 'primary',
    submit: async (f) => {
      const scopes = f.getAll('scope').map(String)
      if (!scopes.length) throw new Error('请至少选择一项权限。')
      const { secret } = await call<{ secret: string }>('POST', KEYS, { name: typed(f), ttl: Number(f.get('ttl')), scopes })
      void load(KEYS)
      return <Secret text={secret} enrols={scopes.includes('enroll')} />
    },
  })

const dropKey = (k: Key) =>
  ask({
    title: `吊销密钥“${k.name}”？`,
    body: <Points of={['使用它的脚本和程序立即失去权限。', '用它登录过的设备不受影响。', '无法撤销。']} />,
    yes: '吊销密钥',
    tone: 'danger',
    submit: async () => {
      await call('DELETE', KEYS + '/' + encodeURIComponent(k.id))
      await done('密钥已吊销', KEYS)
    },
  })

function Until({ k }: { k: Key }) {
  const end = stamp(k.expires)
  if (!end) return '不过期'
  const left = (end - now()) / 1000
  if (left <= 0) return <On tone="off">已过期</On>
  return (
    <>
      {time(end)}
      <small>{span(left)}后到期</small>
    </>
  )
}

export function KeysView() {
  const { data } = useSlot<{ keys: Key[] }>(KEYS)
  const max = useMe().limits.keys
  if (!data)
    return (
      <div>
        <Title>API 密钥</Title>
        <Pending path={KEYS} />
      </div>
    )
  const keys = data.keys
  const full = keys.length >= max
  const make = (
    <button type="button" className="primary" disabled={full} onClick={createKey}>
      创建密钥
    </button>
  )
  return (
    <div>
      <Title
        sub={
          <>
            给脚本、服务器和 AI 助手使用。自己在电脑上登录时不需要密钥。用法见
            <a href="/setup.md">命令与 API 说明</a>。
          </>
        }
        acts={keys.length > 0 && make}
      >
        API 密钥
      </Title>
      <Stale paths={[KEYS]} />
      {full && <p className="note">{`已经有 ${keys.length} 把密钥，到了上限。请先吊销不用的。`}</p>}
      {keys.length ? (
        <div className="card">
          <Table
            name="keys"
            heads={['名称', '权限', '有效期', '最近使用', '操作']}
            rows={keys.map((k) => ({
              key: k.id,
              cells: [
                <>
                  {k.name}
                  <small className="mono">{k.prefix}_…</small>
                </>,
                k.scopes.map((x) => SCOPE[x]?.[0] ?? x).join('、'),
                <Until key="until" k={k} />,
                stamp(k.used) ? (
                  <>
                    {ago(k.used, now())}
                    <small>{`共 ${num(k.usedCount)} 次`}</small>
                  </>
                ) : (
                  '没有使用过'
                ),
                <button key="drop" type="button" className="risky" aria-label={'吊销密钥 ' + k.name} onClick={() => dropKey(k)}>
                  吊销
                </button>,
              ],
            }))}
          />
          <p className="dim pad">{`${keys.length} / ${max} 把`}</p>
        </div>
      ) : (
        <Blank title="还没有密钥" text="需要让脚本登录设备或读取状态时，再创建一把。">
          {make}
        </Blank>
      )}
    </div>
  )
}
