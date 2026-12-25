'use client'
// Everything the account console can change, each with its question asked first.
import { messageOf } from '@/lib/api'
import { ms } from '@/lib/format'
import { MODE } from '@/lib/meaning'
import { loginCommand } from '@/lib/commands'
import { accountRoute, toDevice } from '@/lib/routes'
import type { Device, Mode, Service } from '@/lib/types'
import { Field, Points, typed } from '@/hub/pieces'
import { ask, call, DEVICES, done, load, SERVICES, toast } from '@/hub/store'

const device = (d: Device) => DEVICES + '/' + encodeURIComponent(d.id)
const service = (s: Service) => SERVICES + encodeURIComponent(s.id)
const patch = (s: Service, change: { name?: string; paused?: boolean; mode?: string; allow?: string[] }) =>
  call('PATCH', service(s), change)

export const renameDevice = (d: Device) =>
  ask({
    title: '给设备改名',
    body: (
      <Field
        label="名字"
        note="命令里用它指代这台设备，例如 whale connect 设备名/服务名。改名后，已经写在脚本里的旧名字会失效。"
        value={d.name}
      />
    ),
    yes: '保存',
    tone: 'primary',
    submit: async (f) => {
      await call('PATCH', device(d), { name: typed(f) })
      await done('名字已修改')
    },
  })

export const revokeDevice = (d: Device) =>
  ask({
    title: `吊销“${d.name}”的密钥？`,
    body: (
      <Points
        of={[
          '这台设备立即断开，它手里的密钥不能再用。',
          '设备的位置、它的服务和地址都保留。',
          <>
            要恢复，在那台机器上重新运行 <code>{loginCommand(location.origin)}</code> 并批准。
          </>,
          '别的机器用同样的名字登录时，经你批准也可以接替这个位置。',
        ]}
      />
    ),
    yes: '吊销密钥',
    tone: 'danger',
    submit: async () => {
      await call('DELETE', device(d) + '/key')
      await done('密钥已吊销，设备已断开')
    },
  })

export const removeDevice = (d: Device) =>
  ask({
    title: `移除“${d.name}”？`,
    body: (
      <Points
        of={[
          '设备立即断开，不再属于你的账号。',
          d.services.length
            ? `它的 ${d.services.length} 个服务（${d.services.map((s) => s.name).join('、')}）一起删除，地址永久失效。`
            : '它没有服务。',
          '无法撤销。那台机器上的 whale 程序不会被卸载。',
        ]}
      />
    ),
    yes: '移除设备',
    tone: 'danger',
    submit: async () => {
      await call('DELETE', device(d))
      location.hash = '#/'
      await done('设备已移除')
    },
  })

export const renameService = (s: Service) =>
  ask({
    title: '给服务改名',
    body: (
      <Field
        label="名字"
        note="小写字母开头，只用小写字母、数字和连字符。对外的地址不变，whale connect 命令要用新名字。"
        value={s.name}
      />
    ),
    yes: '保存',
    tone: 'primary',
    submit: async (f) => {
      await patch(s, { name: typed(f).trim() })
      await done('名字已修改')
    },
  })

export const pause = (s: Service) =>
  ask({
    title: `暂停“${s.name}”？`,
    body: <Points of={['正在进行的连接立即断开，恢复之前谁都不能访问。', '地址和设置保留，可以随时恢复。']} />,
    yes: '暂停服务',
    tone: 'danger',
    submit: async () => {
      await patch(s, { paused: true })
      await done('服务已暂停')
    },
  })

export async function resume(s: Service): Promise<void> {
  try {
    await patch(s, { paused: false })
    await done('服务已恢复，设备一分钟内会重新接上')
  } catch (e) {
    toast('没有恢复：' + messageOf(e))
  }
}

export const removeService = (s: Service) =>
  ask({
    title: `删除服务“${s.name}”？`,
    body: (
      <Points
        of={[
          '正在进行的连接立即断开。',
          s.address ? '它的地址永久失效，以后重新添加会得到新地址。' : '以后需要时，要在设备上重新添加。',
          '不影响设备上的程序本身。',
        ]}
      />
    ),
    yes: '删除服务',
    tone: 'danger',
    submit: async () => {
      await call('DELETE', service(s))
      const at = accountRoute(location.hash)
      if (at.view === 'service' && at.id === s.id) location.hash = toDevice(s.device.id)
      await done('服务已删除')
    },
  })

export const readdress = (s: Service, changed: () => void) =>
  ask({
    title: `更换“${s.name}”的地址？`,
    body: (
      <Points
        of={[
          '旧地址立即失效，经由它的连接会断开。',
          '每个还在使用旧地址的人和应用，都需要换成新地址。',
          '旧地址无法恢复。',
        ]}
      />
    ),
    yes: '更换地址',
    tone: 'danger',
    submit: async () => {
      await call('POST', service(s) + '/address', {})
      changed()
      await done('地址已更换，旧地址不能再用')
    },
  })

export const narrow = (s: Service, to: Mode) =>
  ask({
    title: `把“${s.name}”收紧为${MODE[to][0]}？`,
    body: (
      <Points
        of={[
          to === 'private'
            ? '现在的地址永久失效，以后重新放宽会得到新地址。'
            : '地址不变，但以后只有你自己能打开，打开时要用你的 GitHub 账号登录。',
          '经由地址的连接会断开。',
          '在控制台里不能再放宽，需要到提供它的设备上操作。',
        ]}
      />
    ),
    yes: '收紧访问范围',
    tone: 'danger',
    submit: async () => {
      await patch(s, { mode: to })
      await done('访问范围已收紧')
    },
  })

export function limit(s: Service, devices: Device[]) {
  const may = devices.filter((d) => d.id !== s.device.id && (!s.allow.length || s.allow.includes(d.id)))
  ask({
    title: '限定可以连接的设备',
    body: (
      <>
        <p className="dim">
          取消勾选的设备会立即断开，不能再连接。之后要加回来，需要到提供服务的设备上操作。
          {!s.allow.length && '保存后，以后新登录的设备也不会自动获得权限。'}
        </p>
        <fieldset className="f">
          <legend>允许连接</legend>
          {may.length ? (
            <div className="pick">
              {may.map((d) => (
                <label className="check" key={d.id}>
                  <input type="checkbox" name="d" value={d.id} defaultChecked />
                  <span>{d.name}</span>
                </label>
              ))}
            </div>
          ) : (
            <small>账号里没有其他设备。保存后，以后登录的设备也不能连接。</small>
          )}
        </fieldset>
      </>
    ),
    yes: '保存',
    tone: 'primary',
    submit: async (f) => {
      const chosen = f.getAll('d').map(String)
      await patch(s, { allow: chosen.length ? chosen : [s.device.id] }) // its own device alone: nobody else
      await done('名单已更新')
    },
  })
}

export async function probe(s: Service): Promise<void> {
  try {
    const p = await call<Service['probe']>('POST', service(s) + '/probe', {}, 40000)
    toast(p.state === 'ok' ? `检查通过，用时 ${ms(p.ms)}` : `检查没有通过：${p.error}`)
  } catch (e) {
    toast('检查没有完成：' + messageOf(e))
  }
  await load(DEVICES)
}
