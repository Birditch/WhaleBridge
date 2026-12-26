// Localized content tables for the front page: install steps, platforms, templates, and access modes.
import type { ReactNode } from 'react'
import { installCommand, loginCommand } from '@/lib/commands'
import type { Locale } from '@/lib/locale'
import type { Mode } from '@/lib/types'

export interface Step {
  id: string
  title: string
  command: (origin: string) => string
  /** What the button copies, as a screen reader says it after the word for copying. */
  copies: string
  note: ReactNode
}

export const STEPS_BY_LOCALE: Record<Locale, Step[]> = {
  zh: [
    {
      id: 'install',
      title: '安装 whale',
      command: installCommand,
      copies: '安装命令',
      note: (
        <>
          适用于 macOS 和 Linux。装完后新开一个终端，让 <code>whale</code> 命令生效。
        </>
      ),
    },
    {
      id: 'login',
      title: '登录这台设备',
      command: loginCommand,
      copies: '登录命令',
      note: '用 GitHub 登录，核对验证码后批准。没有浏览器的服务器会显示一个地址，用别的设备打开即可。',
    },
    {
      id: 'expose',
      title: '接出一个服务',
      command: () => 'whale service add ssh',
      copies: ' whale service add ssh',
      note: (
        <>
          接出本机 22 端口的 SSH（私有模式），或改为 <code>whale service add web 3000</code>、<code>whale up orca</code>。
        </>
      ),
    },
  ],
  en: [
    {
      id: 'install',
      title: 'Install whale',
      command: installCommand,
      copies: 'install command',
      note: (
        <>
          For macOS and Linux. Open a new terminal afterwards so <code>whale</code> is in your PATH.
        </>
      ),
    },
    {
      id: 'login',
      title: 'Sign in this device',
      command: loginCommand,
      copies: 'login command',
      note: 'Sign in with GitHub, verify the code, and approve. Headless servers print a URL you can open on any device.',
    },
    {
      id: 'expose',
      title: 'Expose a service',
      command: () => 'whale service add ssh',
      copies: 'whale service add ssh',
      note: (
        <>
          Exposes local SSH on port 22 (private), or run <code>whale service add web 3000</code> / <code>whale up orca</code>.
        </>
      ),
    },
  ],
}

export interface Platform {
  system: string
  badge: string
  experimental?: boolean
  install: ReactNode
  background: ReactNode
}

// Keep in step with README "平台支持" / "Platform support".
export const PLATFORMS_BY_LOCALE: Record<Locale, Platform[]> = {
  zh: [
    {
      system: 'macOS',
      badge: 'arm64 · amd64',
      install: '一键安装脚本或源码构建',
      background: '用户级登录项：登录系统后自动运行（launchd）',
    },
    {
      system: 'Linux',
      badge: 'amd64 · arm64',
      install: '安装脚本；另有 deb、rpm 安装包',
      background: (
        <>
          systemd 用户服务；deb / rpm 为系统级服务。无 systemd 时自行保持 <code>whale daemon</code> 运行
        </>
      ),
    },
    {
      system: 'Windows',
      badge: '实验性',
      experimental: true,
      install: (
        <>
          手动下载：<a href="/dl/whalebridge-windows-amd64.exe">amd64</a>、
          <a href="/dl/whalebridge-windows-arm64.exe">arm64</a>
        </>
      ),
      background: (
        <>
          实验性：手动下载的程序需自行保持 <code>whale daemon</code> 运行；系统服务已编写但尚未在真机完整验证
        </>
      ),
    },
  ],
  en: [
    {
      system: 'macOS',
      badge: 'arm64 · amd64',
      install: 'Install script or build from source',
      background: 'User login item: starts automatically on login (launchd)',
    },
    {
      system: 'Linux',
      badge: 'amd64 · arm64',
      install: 'Install script; deb and rpm packages available',
      background: (
        <>
          systemd user service; deb / rpm use a system service. Without systemd, keep <code>whale daemon</code> running
        </>
      ),
    },
    {
      system: 'Windows',
      badge: 'Experimental',
      experimental: true,
      install: (
        <>
          Manual download: <a href="/dl/whalebridge-windows-amd64.exe">amd64</a>,{' '}
          <a href="/dl/whalebridge-windows-arm64.exe">arm64</a>
        </>
      ),
      background: (
        <>
          Experimental: manual binary requires running <code>whale daemon</code>; system service is implemented but not yet verified on live hardware
        </>
      ),
    },
  ],
}

export const KINDS_BY_LOCALE: Record<Locale, [what: string, command: string][]> = {
  zh: [
    ['Orca 远程访问', 'whale up orca'],
    ['SSH 登录', 'whale service add ssh'],
    ['HTTP 网页应用', 'whale service add web 3000'],
    ['私有 HTTP 接口', 'whale service add api 8080'],
    ['WebSocket 服务', 'whale service add ws 9000 --mode link'],
    ['数据库 / 任意 TCP', 'whale service add tcp 5432 --name db'],
    ['游戏服务器 / 任意 UDP', 'whale service add udp 27015 --name game'],
    ['局域网 NAS 管理页', 'whale service add nas 192.168.1.20:5000 --allow-lan'],
    ['远程桌面 (RDP / VNC)', 'whale service add rdp'],
  ],
  en: [
    ['Orca remote access', 'whale up orca'],
    ['SSH login', 'whale service add ssh'],
    ['HTTP web app', 'whale service add web 3000'],
    ['Private HTTP API', 'whale service add api 8080'],
    ['WebSocket service', 'whale service add ws 9000 --mode link'],
    ['Database / any TCP', 'whale service add tcp 5432 --name db'],
    ['Game server / any UDP', 'whale service add udp 27015 --name game'],
    ['LAN NAS admin panel', 'whale service add nas 192.168.1.20:5000 --allow-lan'],
    ['Remote desktop (RDP)', 'whale service add rdp'],
  ],
}

export interface ModeCard {
  name: string
  mode: Mode
  who: string
  services: string
  needs: ReactNode
  relaySees: string
}

export const MODES_BY_LOCALE: Record<Locale, ModeCard[]> = {
  zh: [
    {
      name: '私有',
      mode: 'private',
      who: '你账号里的其他设备，可再限定到其中几台',
      services: 'TCP · UDP · HTTP · WebSocket',
      needs: (
        <>
          装有 <code>whale</code> 并登录同账号，运行 <code>whale connect</code>
        </>
      ),
      relaySees: '转发原始字节；SSH、HTTPS 等应用加密内容不可见',
    },
    {
      name: '登录后访问',
      mode: 'login',
      who: '只有你自己，打开时用你的 GitHub 账号登录',
      services: 'HTTP (自动 HTTPS)',
      needs: '任意电脑或手机浏览器，免装客户端',
      relaySees: 'HTTPS 在中继终止，可见明文网页请求与应答',
    },
    {
      name: '凭地址访问',
      mode: 'link',
      who: '持有随机密钥地址的任何人（地址等同密码）',
      services: 'WebSocket (WSS)',
      needs: '支持填写 WSS 地址的应用（如 Orca），免装客户端',
      relaySees: 'WSS 在中继终止，应用自身加密内容除外',
    },
    {
      name: '公开',
      mode: 'public',
      who: '互联网上的任何人（需在设备上显式确认）',
      services: 'HTTP (自动 HTTPS)',
      needs: '浏览器或任意 HTTP 客户端',
      relaySees: '同“登录后访问”，中继作为反向代理处理明文 HTTP',
    },
  ],
  en: [
    {
      name: 'Private',
      mode: 'private',
      who: 'Other devices in your account, optionally limited to a specific list',
      services: 'TCP · UDP · HTTP · WebSocket',
      needs: (
        <>
          <code>whale</code> signed in to the same account, using <code>whale connect</code>
        </>
      ),
      relaySees: 'Raw forwarded bytes; app-encrypted traffic (SSH, HTTPS) stays opaque',
    },
    {
      name: 'Login',
      mode: 'login',
      who: 'Only you: open it and sign in with your GitHub account',
      services: 'HTTP (Managed HTTPS)',
      needs: 'Any desktop or mobile browser—nothing to install',
      relaySees: 'HTTPS terminates at the relay; plaintext HTTP is visible',
    },
    {
      name: 'Link',
      mode: 'link',
      who: 'Anyone holding the random secret URL (treat as a password)',
      services: 'WebSocket (WSS)',
      needs: 'Any app accepting a WSS address (such as Orca)—nothing to install',
      relaySees: 'WSS terminates at the relay; app-level encryption remains opaque',
    },
    {
      name: 'Public',
      mode: 'public',
      who: 'Anyone on the internet (requires explicit confirmation on the device)',
      services: 'HTTP (Managed HTTPS)',
      needs: 'Any browser or HTTP client',
      relaySees: 'Same as Login; the relay reverse-proxies plaintext HTTP',
    },
  ],
}
