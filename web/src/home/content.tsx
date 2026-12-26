// What the front page says about installing. Change the wording here and nowhere else.
import type { ReactNode } from 'react'
import { installCommand, loginCommand } from '@/lib/commands'

export interface Step {
  title: string
  command: (origin: string) => string
  /** What the copy button is called for a screen reader. */
  copies: string
  note: ReactNode
}

export const STEPS: Step[] = [
  {
    title: '安装 whale',
    command: installCommand,
    copies: '复制安装命令',
    note: (
      <>
        适用于 macOS 和 Linux。装完后新开一个终端，让 <code>whale</code> 命令生效。
      </>
    ),
  },
  {
    title: '登录这台设备',
    command: loginCommand,
    copies: '复制登录命令',
    note: '用 GitHub 登录，核对验证码后批准。没有浏览器的服务器会显示一个地址，用别的设备打开即可。',
  },
  {
    title: '接出一个服务',
    command: () => 'whale service add web 3000',
    copies: '复制 whale service add web 3000',
    note: '把本机 3000 端口的网页接出来，默认只有你自己能打开：在别的电脑或手机上打开网址，用你的 GitHub 账号登录。',
  },
]

export interface Platform {
  system: string
  install: ReactNode
  background: ReactNode
}

// Keep this in step with the table "平台支持" of the README: what is said
// here is what was built and how far it was tried, no more.
export const PLATFORMS: Platform[] = [
  { system: 'macOS', install: '安装脚本', background: '登录项：登录系统后自动运行（launchd）' },
  {
    system: 'Linux',
    install: '安装脚本；另有 deb、rpm 安装包',
    background: (
      <>
        systemd 用户服务；用 deb、rpm 安装时是系统服务。没有 systemd 时，自行保持 <code>whale daemon</code> 运行
      </>
    ),
  },
  {
    system: 'Windows',
    install: (
      <>
        实验性。手动下载：<a href="/dl/whalebridge-windows-amd64.exe">amd64</a>、
        <a href="/dl/whalebridge-windows-arm64.exe">arm64</a>
      </>
    ),
    background: (
      <>
        实验性：手动下载的程序没有后台服务，需自行保持 <code>whale daemon</code>{' '}
        运行；系统服务已经写好，但还没有在真机上运行过
      </>
    ),
  },
]

export const KINDS: [what: string, command: string][] = [
  ['SSH', 'whale service add ssh'],
  ['HTTP 接口', 'whale service add api 8080'],
  ['WebSocket', 'whale service add ws 9000'],
  ['数据库等任意 TCP', 'whale service add tcp 5432 --name db'],
  ['游戏服务器等任意 UDP', 'whale service add udp 27015 --name game'],
  ['Windows 远程桌面', 'whale service add rdp'],
  ['局域网里的 NAS', 'whale service add nas 192.168.1.20:80 --allow-lan'],
]

export const MODES: { name: string; mode: string; who: string; services: string; needs: ReactNode }[] = [
  {
    name: '私有',
    mode: 'private',
    who: '你账号里的设备，可以再限定到其中几台',
    services: '全部：TCP、UDP、HTTP、WebSocket',
    needs: (
      <>
        装有 whale 并登录同一账号，运行 <code>whale connect</code>
      </>
    ),
  },
  { name: '登录后访问', mode: 'login', who: '只有你自己，打开时用你的 GitHub 账号登录', services: 'HTTP', needs: '任何浏览器，不用安装 whale' },
  {
    name: '凭地址访问',
    mode: 'link',
    who: '拿到地址的任何人，地址里带有随机密钥',
    services: 'WebSocket',
    needs: '能填写 WebSocket 地址的应用',
  },
  { name: '公开', mode: 'public', who: '任何人', services: 'HTTP', needs: '浏览器或任何 HTTP 客户端' },
]
