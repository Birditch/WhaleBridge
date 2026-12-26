// Detailed, accurate usage scenario playbooks in Chinese and English.
// Every command, flag, and security boundary matches internal/templates/templates.go,
// docs/guide.md, and docs/orca-integration.md.
import type { Locale } from '@/lib/locale'

export type ScenarioId = 'orca' | 'ssh' | 'http' | 'tcp' | 'nas' | 'desktop' | 'ws'

export type VisitorRequirement = 'none' | 'whale' | 'either'

export interface ScenarioStep {
  title: string
  description: string
  command?: string
  kind?: 'shell' | 'config'
}

export interface ScenarioMethod {
  id: string
  title: string
  badge: string
  summary: string
  flow: [visitor: string, link: string, target: string]
  hostSteps: ScenarioStep[]
  clientSteps: ScenarioStep[]
}

export interface Scenario {
  id: ScenarioId
  label: string
  shortTag: string
  title: string
  tagline: string
  proto: string
  modes: string[]
  visitor: VisitorRequirement
  experimental?: boolean
  methods: ScenarioMethod[]
  tips: string[]
}

export const SCENARIOS: Record<Locale, Scenario[]> = {
  zh: [
    {
      id: 'orca',
      label: 'Orca',
      shortTag: 'AI 远程开发',
      title: '远程连接 Orca 桌面与手机端',
      tagline: '把主力机上运行的 Orca（默认端口 6768）安全接出，在外用另一台电脑或手机随时接管终端与 AI 智能体。',
      proto: 'WebSocket',
      modes: ['link', 'private'],
      visitor: 'either',
      experimental: true,
      methods: [
        {
          id: 'orca-link',
          title: '方式一：公开链接快速配对（推荐 · 电脑与手机免装 whale）',
          badge: 'WSS · link',
          summary: '访问端无需安装鲸桥，由 whale pair 把 WSS 密钥地址交给 Orca 生成配对链接或手机二维码。',
          flow: ['另一台电脑 / 手机 Orca', 'WSS + 130 位密钥', '本机 Orca :6768'],
          hostSteps: [
            {
              title: '1. 登录并接出 Orca 服务',
              description: '默认目标为 127.0.0.1:6768（若 Orca 用了其他端口，改为 whale service add orca 7000）。',
              command: 'whale up orca',
            },
            {
              title: '2. 生成配对链接或手机二维码',
              description: '调用本机 Orca 生成含鲸桥地址的配对链接；手机扫码请使用 --mobile。',
              command: 'whale pair\n# 手机端扫码配对：\nwhale pair --mobile',
            },
          ],
          clientSteps: [
            {
              title: '3. 在另一台设备的 Orca 中添加服务器',
              description: '打开 Settings → Remote Orca Servers → Add server，粘贴生成的链接后点 Connect；手机端直接扫码。',
            },
            {
              title: '找不到 orca 命令行时的手动方式',
              description: '运行下方命令查看 WSS 地址，再在 Orca 的 Settings → Remote Orca Servers → Share → Custom address 中填入该地址创建链接。',
              command: 'whale service address orca',
            },
          ],
        },
        {
          id: 'orca-private',
          title: '方式二：回环入口 + 双向证书（更严格 · 仅限桌面端）',
          badge: 'mTLS · private',
          summary: '两台电脑均安装 whale 并登录同一账号，访问端必须出示设备证书，光有 Orca 链接无法连接。',
          flow: ['客户端 Orca → 127.0.0.1:17681', 'mTLS 1.3 私有隧道', '本机 Orca :6768'],
          hostSteps: [
            {
              title: '1. 将服务收紧为私有模式',
              description: '原有公开链接立即永久作废，只允许同账号设备连接。',
              command: 'whale service update orca --mode private',
            },
            {
              title: '2. 生成指向本机回环端口的配对链接',
              description: '注意端口必须与访问端 --listen 保持一致，切勿省略端口。',
              command: 'orca pair --address ws://127.0.0.1:17681',
            },
          ],
          clientSteps: [
            {
              title: '3. 在访问端打开本地回环入口',
              description: '将 mini 替换为被连接电脑的设备名，保持命令运行。',
              command: 'whale connect mini/orca --listen 127.0.0.1:17681',
            },
            {
              title: '4. 在 Orca 中勾选隧道选项并添加',
              description: '打开 Add server 粘贴链接，勾选 “I reach this address through an SSH tunnel” 后点击 Add via tunnel。',
            },
          ],
        },
      ],
      tips: [
        '当前 Orca 真实配对流程标记为实验性（基于 Orca 文档与源码核对，尚未完成端到端真机全流程验证）。',
        'link 模式下的配对链接同时包含中继密钥与 Orca 令牌，请等同密码保管；泄露时运行 whale service address orca --renew 并配合 orca pair revoke <id> 撤销。',
        '桌面版 Orca 首次生成网络配对可能将监听从 127.0.0.1 扩大到全部网卡；如需固定只听回环，可改用 orca serve --bind 127.0.0.1。',
      ],
    },
    {
      id: 'ssh',
      label: 'SSH',
      shortTag: '终端 / IDE 远程',
      title: 'SSH 远程登录、SCP 与编辑器 Remote-SSH',
      tagline: '无需暴露 22 端口到公网，直接通过 ProxyCommand 无缝衔接 ssh、scp、rsync 及 VS Code / Cursor 远程开发。',
      proto: 'TCP',
      modes: ['private'],
      visitor: 'whale',
      methods: [
        {
          id: 'ssh-direct',
          title: '标准接入（端到端 SSH 加密）',
          badge: 'TCP · private',
          summary: '鲸桥仅负责在两台已认证设备间转发加密字节，SSH 自身的密钥校验与加密照常生效，中继无法读取会话内容。',
          flow: ['ssh / Remote-SSH', 'ProxyCommand --stdio (mTLS)', '本机 sshd :22'],
          hostSteps: [
            {
              title: '1. 确认系统已开启 SSH 服务',
              description: 'macOS 在「系统设置 → 通用 → 共享 → 远程登录」中开启；Linux 确认 sshd 正在监听 22 端口。',
            },
            {
              title: '2. 接出 SSH 服务',
              description: '默认私有模式（仅同账号设备可连），指向 127.0.0.1:22；非默认端口可写 whale service add ssh 2222。',
              command: 'whale service add ssh',
            },
          ],
          clientSteps: [
            {
              title: '3. 临时直接登录',
              description: '在另一台登录同一账号的设备上运行，将 alice 与 mini 替换为你的用户名和设备名。',
              command: "ssh -o ProxyCommand='whale connect mini/ssh --stdio' alice@mini",
            },
            {
              title: '4. 写入 ~/.ssh/config（推荐长期使用）',
              description: '配置后即可直接使用 ssh mini、scp、rsync 以及 VS Code / Cursor Remote-SSH。若提示找不到 whale，请写完整路径（如 ~/.local/bin/whale）。',
              kind: 'config',
              command: 'Host mini\n    User alice\n    ProxyCommand whale connect mini/ssh --stdio',
            },
          ],
        },
      ],
      tips: [
        'SSH 具备独立的端到端加密与主机指纹校验，即便经过第三方中继也无法窃听命令和文件传输。',
        '多人共用一台客户端机器时，使用 --stdio 不会开放任何本地监听端口，比 --listen 更安全。',
        '想限制仅特定笔记本可连，在主机上运行：whale service update ssh --allow laptop。',
      ],
    },
    {
      id: 'http',
      label: 'HTTP / HTTPS',
      shortTag: '网页与 API',
      title: 'HTTP / HTTPS 网页应用、开发预览与接口',
      tagline: '按访问对象选择模式：给自己的网页用浏览器免装登录（HTTPS），公开站点显式开放，程序接口或端到端 HTTPS 走私有通道。',
      proto: 'HTTP / TCP',
      modes: ['login', 'public', 'private'],
      visitor: 'either',
      methods: [
        {
          id: 'http-browser',
          title: '场景 A：浏览器直接访问（自动 HTTPS · GitHub 登录或公开）',
          badge: 'HTTP · login / public',
          summary: '门户配置网页域名后自动分配 https:// 子域名并处理 TLS 证书，手机或任意电脑打开浏览器即可访问，同时支持 WebSocket 升级。',
          flow: ['任意浏览器', 'HTTPS (GitHub 登录 / 公开)', '本机 Web :3000'],
          hostSteps: [
            {
              title: '1. 仅自己通过浏览器访问（login 模式）',
              description: '打开网址时需用你的 GitHub 账号登录门户（一次验证管 12 小时），他人无法进入。',
              command: 'whale service add web 3000',
            },
            {
              title: '2. 需要对所有人开放（public 模式 · 需显式确认）',
              description: '适合公开演示或 Webhook；服务自身必须做好鉴权，切勿公开开发服务器或无密码管理页。',
              command: 'whale service add web 3000 --mode public',
            },
          ],
          clientSteps: [
            {
              title: '3. 在控制台或终端获取 HTTPS 地址',
              description: '浏览器打开形如 https://web-xxxx.<网页域名> 的地址即可，无需安装客户端。',
              command: 'whale service list',
            },
          ],
        },
        {
          id: 'http-api-https',
          title: '场景 B：私有 HTTP 接口 & 端到端 HTTPS 透传',
          badge: 'HTTP / TCP · private',
          summary: 'curl、脚本和程序无法走浏览器登录，使用 api 私有模板；若本地服务本身带 TLS 证书且不想让中继解密，直接用 tcp 模板透传 HTTPS。',
          flow: ['curl / 浏览器 → 127.0.0.1:18080', 'mTLS 1.3 私有隧道', '本机 API / HTTPS'],
          hostSteps: [
            {
              title: '1. 接出私有 HTTP API 或端到端 HTTPS',
              description: 'api 模板默认为 private 模式；若要中继完全看不到 HTTPS 载荷，请使用 tcp 模式直接转发 443 端口。',
              command: '# 私有 HTTP 接口：\nwhale service add api 8080\n# 端到端 HTTPS 透传（中继无法解密）：\nwhale service add tcp 443 --name https-site',
            },
          ],
          clientSteps: [
            {
              title: '2. 在访问端映射本机端口',
              description: '映射后即可通过 http://127.0.0.1:18080（或 https://127.0.0.1:8443）正常调用。',
              command: 'whale connect mini/api --listen 127.0.0.1:18080\n# 端到端 HTTPS 对应：\nwhale connect mini/https-site --listen 127.0.0.1:8443',
            },
          ],
        },
      ],
      tips: [
        'login 和 public 模式要求门户运营者已配置网页域名；未配置时 web 模板会自动回退为 private 模式。',
        '门户转发 HTTP 时会附带 X-Forwarded-For、X-Forwarded-Proto 与 X-Forwarded-Host，并保留 /_whale/ 路径前缀。',
        'Vite、Next.js、Webpack 等开发服务器若拦截未知 Host，请在配置中放行对应的隧道域名。',
      ],
    },
    {
      id: 'tcp',
      label: '数据库 / TCP',
      shortTag: 'DB · Redis · gRPC',
      title: '数据库、Redis、gRPC 与任意 TCP 服务',
      tagline: '将内网 PostgreSQL、MySQL、Redis、内部中间件或自定义 TCP 端口安全映射到本地回环地址。',
      proto: 'TCP',
      modes: ['private'],
      visitor: 'whale',
      methods: [
        {
          id: 'tcp-port',
          title: '本地回环端口映射',
          badge: 'TCP · private',
          summary: 'TCP 服务仅支持私有模式，由两端设备证书严格鉴权，不对外暴露任何公网入口。',
          flow: ['psql / GUI → 127.0.0.1:15432', 'mTLS 1.3 私有隧道', '本机 DB :5432'],
          hostSteps: [
            {
              title: '1. 接出 TCP 端口并命名',
              description: '以 PostgreSQL（5432）为例，按需改为 3306（MySQL）、6379（Redis）或任意自定义端口。',
              command: 'whale service add tcp 5432 --name db',
            },
            {
              title: '2. 可选：只允许指定设备连接',
              description: '收窄到常用的几台工作机，进一步缩小暴露面。',
              command: 'whale service update db --allow laptop,office-mac',
            },
          ],
          clientSteps: [
            {
              title: '3. 在本机开启转发端口',
              description: '省略 --listen 时系统自动分配端口；运行期间访问本机端口即直达远端服务。',
              command: 'whale connect mini/db --listen 127.0.0.1:15432',
            },
            {
              title: '4. 用常用客户端连接',
              description: '直接使用命令行或 TablePlus、DataGrip、DBeaver 等工具连接本机端口。',
              command: 'psql -h 127.0.0.1 -p 15432 -U postgres',
            },
          ],
        },
      ],
      tips: [
        '请继续保留数据库自身的账户密码认证，敏感数据建议同时开启数据库 TLS，防止中继读取明文流量。',
        '连通性排错时，在客户端先运行 whale ping mini/db，再在服务端运行 whale doctor 逐层定位。',
      ],
    },
    {
      id: 'nas',
      label: '局域网 NAS',
      shortTag: '家庭内网穿透',
      title: '局域网 NAS、路由器与 HomeLab 管理页',
      tagline: '无需在每台 NAS 或路由器上安装客户端——只要内网里有一台运行 whale 的电脑或树莓派，即可跳板访问局域网管理页。',
      proto: 'HTTP',
      modes: ['login', 'private'],
      visitor: 'either',
      methods: [
        {
          id: 'nas-lan',
          title: '经内网宿主机接出局域网地址（--allow-lan）',
          badge: 'HTTP · --allow-lan',
          summary: '默认情况下鲸桥只允许指向 127.0.0.1，加上 --allow-lan 并填写内网 IP 后，可安全代理同局域网内的设备。',
          flow: ['浏览器 / whale connect', 'HTTPS (login) 或 mTLS', '内网主机 → 192.168.1.20:5000'],
          hostSteps: [
            {
              title: '1. 在局域网内一台常开的 Mac / Linux 上接出 NAS',
              description: '将 192.168.1.20:5000 换成你的群晖、TrueNAS、PVE 或路由器内网地址。',
              command: 'whale service add nas 192.168.1.20:5000 --allow-lan',
            },
          ],
          clientSteps: [
            {
              title: '2. 浏览器登录访问（或私有模式端口映射）',
              description: '若门户配置了网页域名，直接在控制台点开链接用 GitHub 登录后即可访问；否则在另一台电脑运行：',
              command: 'whale connect home/nas --listen 127.0.0.1:15000',
            },
          ],
        },
      ],
      tips: [
        '公网 IP 目标永远会被拒绝，--allow-lan 仅放行私网 / 局域网地址。',
        '切勿把 NAS、路由器或 HomeLab 管理界面设为 --mode public，请始终使用 login 或 private。',
      ],
    },
    {
      id: 'desktop',
      label: '远程桌面',
      shortTag: 'RDP · VNC',
      title: 'Windows 远程桌面（RDP）与 macOS 屏幕共享（VNC）',
      tagline: '在外安全接管家里的 Windows 或 macOS 桌面，不向公网暴露 3389 / 5900 高危端口。',
      proto: 'TCP',
      modes: ['private'],
      visitor: 'whale',
      methods: [
        {
          id: 'desktop-rdp-vnc',
          title: '私有隧道映射本地桌面端口',
          badge: 'TCP · private',
          summary: '通过同账号双向证书隧道将远端 3389 或 5900 端口映射到本机回环地址，再用系统原生客户端直连。',
          flow: ['RDP / 屏幕共享客户端', 'mTLS 1.3 私有隧道', '远程主机 :3389 / :5900'],
          hostSteps: [
            {
              title: '1. 在被控电脑上接出 RDP 或 VNC',
              description: '先在系统设置中开启“远程桌面”或 macOS“屏幕共享”，再运行对应模板命令。',
              command: '# Windows 远程桌面（端口 3389）：\nwhale service add rdp\n# macOS 屏幕共享 / VNC（端口 5900）：\nwhale service add vnc',
            },
          ],
          clientSteps: [
            {
              title: '2. 在本地开启端口映射并用客户端连接',
              description: '映射后在 Windows App / Microsoft Remote Desktop 填 127.0.0.1:13389，或在 macOS Finder 按 ⌘K 连接 vnc://127.0.0.1:15900。',
              command: '# 连接 Windows RDP：\nwhale connect win-pc/rdp --listen 127.0.0.1:13389\n# 连接 macOS 屏幕共享：\nwhale connect mini/vnc --listen 127.0.0.1:15900',
            },
          ],
        },
      ],
      tips: [
        'RDP 默认启用 TLS 加密；传统明文 VNC 不加密，建议优先使用 macOS 加密屏幕共享或搭配 SSH 端口转发。',
        'Windows 后台服务当前处于实验阶段，普通终端下可通过保持 whale daemon 运行提供服务。',
      ],
    },
    {
      id: 'ws',
      label: 'WebSocket',
      shortTag: '实时推送 · WSS',
      title: 'WebSocket 实时服务与事件流',
      tagline: '为机器人、实时看板或自研 WebSocket 应用提供免客户端 WSS 密钥地址，或同账号私有接入。',
      proto: 'WebSocket',
      modes: ['link', 'private'],
      visitor: 'either',
      methods: [
        {
          id: 'ws-link',
          title: '凭地址访问（WSS link）或私有转发',
          badge: 'WS · link / private',
          summary: 'link 模式提供带随机密钥的 wss:// 地址供外部应用直连；内部自用则保持默认的 private 模式。',
          flow: ['WebSocket 客户端', 'WSS /t/<secret> 或 mTLS', '本机 WS :9000'],
          hostSteps: [
            {
              title: '1. 接出 WebSocket 服务',
              description: '默认 private 模式；若希望访问方免装 whale，显式加上 --mode link 并取出密钥地址。',
              command: 'whale service add ws 9000 --name events --mode link\nwhale service address events',
            },
          ],
          clientSteps: [
            {
              title: '2. 直接填入 WSS 地址或使用 whale connect',
              description: 'link 模式直接将 wss://<门户>/t/<密钥> 填入客户端即可；private 模式在同账号设备映射端口：',
              command: 'whale connect mini/events --listen 127.0.0.1:19000',
            },
          ],
        },
      ],
      tips: [
        'link 地址只接受 WebSocket Upgrade 握手；直接用普通浏览器打开返回 HTTP 426 属于正常现象。',
        '怀疑地址泄露时，立即运行 whale service address events --renew（或在控制台点“更换地址”），旧地址瞬间作废。',
      ],
    },
  ],
  en: [
    {
      id: 'orca',
      label: 'Orca',
      shortTag: 'Remote AI IDE',
      title: 'Connect to Orca from Desktop or Mobile',
      tagline:
        'Expose Orca running on your workstation (default port 6768) so you can control terminals and AI agents from another laptop or phone with zero open ports.',
      proto: 'WebSocket',
      modes: ['link', 'private'],
      visitor: 'either',
      experimental: true,
      methods: [
        {
          id: 'orca-link',
          title: 'Method 1: Secret WSS link (Recommended · No install on visitor or phone)',
          badge: 'WSS · link',
          summary:
            'The connecting computer or phone needs no WhaleBridge install. whale pair hands the WSS link to Orca so it generates a pairing link or mobile QR code.',
          flow: ['Remote Orca (Desktop / Mobile)', 'WSS + 130-bit secret', 'Local Orca :6768'],
          hostSteps: [
            {
              title: '1. Sign in and expose Orca',
              description: 'Targets 127.0.0.1:6768 by default (for another port, run whale service add orca 7000).',
              command: 'whale up orca',
            },
            {
              title: '2. Generate a pairing link or mobile QR code',
              description: 'Invokes your local Orca CLI with the tunnel URL. Add --mobile to print a QR code for phones.',
              command: 'whale pair\n# Mobile QR code pairing:\nwhale pair --mobile',
            },
          ],
          clientSteps: [
            {
              title: '3. Add the server inside Orca',
              description:
                'Open Settings → Remote Orca Servers → Add server, paste the pairing link, and click Connect (or scan the QR code on mobile).',
            },
            {
              title: 'If the Orca CLI is not in PATH',
              description:
                'Read the WSS URL below, then open Settings → Remote Orca Servers → Share → Custom address in Orca desktop and paste it to create a link.',
              command: 'whale service address orca',
            },
          ],
        },
        {
          id: 'orca-private',
          title: 'Method 2: Local loopback + mTLS (Strictest · Desktop only)',
          badge: 'mTLS · private',
          summary:
            'Both machines install whale under the same account. The visitor must present a WhaleBridge client certificate—having the Orca link alone is not enough.',
          flow: ['Client Orca → 127.0.0.1:17681', 'mTLS 1.3 private tunnel', 'Local Orca :6768'],
          hostSteps: [
            {
              title: '1. Tighten Orca to private mode',
              description: 'Permanently invalidates the public WSS link so only same-account devices can connect.',
              command: 'whale service update orca --mode private',
            },
            {
              title: '2. Generate a loopback pairing link',
              description: 'Match the port to your client --listen port. Never omit the port.',
              command: 'orca pair --address ws://127.0.0.1:17681',
            },
          ],
          clientSteps: [
            {
              title: '3. Open the local loopback tunnel',
              description: 'Replace mini with your host device name and keep this command running.',
              command: 'whale connect mini/orca --listen 127.0.0.1:17681',
            },
            {
              title: '4. Add via tunnel in Orca',
              description:
                'Paste the link in Add server, check “I reach this address through an SSH tunnel”, and click Add via tunnel.',
            },
          ],
        },
      ],
      tips: [
        'Real end-to-end Orca pairing is currently marked experimental (verified against Orca CLI help & source, awaiting full live pairing validation).',
        'A link-mode pairing URL contains both the relay secret and Orca token—treat it as a password. Rotate via whale service address orca --renew and revoke in Orca with orca pair revoke <id>.',
        'The first network pairing in desktop Orca may widen its listener beyond 127.0.0.1. To stay loopback-only, run orca serve --bind 127.0.0.1.',
      ],
    },
    {
      id: 'ssh',
      label: 'SSH',
      shortTag: 'Terminal / Remote-SSH',
      title: 'SSH, SCP, Rsync & Remote-SSH Editors',
      tagline:
        'Access your workstation or server without opening port 22. Plug ProxyCommand into ~/.ssh/config so ssh, scp, rsync, and VS Code / Cursor Remote-SSH just work.',
      proto: 'TCP',
      modes: ['private'],
      visitor: 'whale',
      methods: [
        {
          id: 'ssh-direct',
          title: 'Standard SSH over private tunnel (E2E encrypted)',
          badge: 'TCP · private',
          summary:
            'WhaleBridge forwards encrypted SSH bytes between your authenticated devices. SSH host-key verification and encryption remain end-to-end—the relay cannot inspect sessions.',
          flow: ['ssh / Remote-SSH', 'ProxyCommand --stdio (mTLS)', 'Host sshd :22'],
          hostSteps: [
            {
              title: '1. Ensure SSH is enabled on the host',
              description: 'On macOS enable System Settings → General → Sharing → Remote Login; on Linux ensure sshd listens on port 22.',
            },
            {
              title: '2. Expose SSH',
              description: 'Defaults to private mode pointing to 127.0.0.1:22. For custom ports run whale service add ssh 2222.',
              command: 'whale service add ssh',
            },
          ],
          clientSteps: [
            {
              title: '3. Connect immediately',
              description: 'Run from another device signed in to the same account (replace alice and mini).',
              command: "ssh -o ProxyCommand='whale connect mini/ssh --stdio' alice@mini",
            },
            {
              title: '4. Save in ~/.ssh/config (Recommended)',
              description:
                'Enables plain ssh mini, scp, rsync, and IDE Remote-SSH. Use the full path to whale (e.g. ~/.local/bin/whale) if ssh cannot find it in PATH.',
              kind: 'config',
              command: 'Host mini\n    User alice\n    ProxyCommand whale connect mini/ssh --stdio',
            },
          ],
        },
      ],
      tips: [
        'SSH provides its own end-to-end encryption and host-key verification—the relay sees only opaque ciphertext.',
        'Using --stdio opens no local listening port, making it safer on shared multi-user machines.',
        'Restrict SSH to specific laptops with: whale service update ssh --allow laptop.',
      ],
    },
    {
      id: 'http',
      label: 'HTTP / HTTPS',
      shortTag: 'Web Apps & APIs',
      title: 'HTTP / HTTPS Web Apps, Dev Servers & APIs',
      tagline:
        'Choose the exact exposure level: GitHub-authenticated HTTPS in any browser, explicit public HTTPS sites, private HTTP APIs, or end-to-end TLS passthrough.',
      proto: 'HTTP / TCP',
      modes: ['login', 'public', 'private'],
      visitor: 'either',
      methods: [
        {
          id: 'http-browser',
          title: 'Pattern A: Direct browser access (Managed HTTPS · Login or Public)',
          badge: 'HTTP · login / public',
          summary:
            'When the hub has a web domain configured, it provisions an https:// subdomain with TLS and WebSocket upgrade support—no client install needed.',
          flow: ['Any browser', 'HTTPS (GitHub Login / Public)', 'Local Web :3000'],
          hostSteps: [
            {
              title: '1. Private browser access for yourself (login mode)',
              description: 'Visitors sign in with GitHub; only your account gets through (valid for 12 hours).',
              command: 'whale service add web 3000',
            },
            {
              title: '2. Public website or webhook (public mode · explicit confirm)',
              description: 'Open to everyone. Ensure your app enforces its own auth; never make dev servers or admin panels public.',
              command: 'whale service add web 3000 --mode public',
            },
          ],
          clientSteps: [
            {
              title: '3. Copy the HTTPS URL from the CLI or console',
              description: 'Open https://web-xxxx.<web-domain> in any desktop or mobile browser.',
              command: 'whale service list',
            },
          ],
        },
        {
          id: 'http-api-https',
          title: 'Pattern B: Private HTTP API or End-to-End HTTPS Passthrough',
          badge: 'HTTP / TCP · private',
          summary:
            'CLI scripts and curl cannot complete browser OAuth—use the private api template. For end-to-end HTTPS where the relay cannot decrypt TLS, tunnel port 443 as TCP.',
          flow: ['curl / Browser → 127.0.0.1:18080', 'mTLS 1.3 private tunnel', 'Local API / HTTPS'],
          hostSteps: [
            {
              title: '1. Expose a private HTTP API or E2E HTTPS port',
              description: 'api defaults to private mode; tcp forwards raw TLS untouched for end-to-end HTTPS.',
              command: '# Private HTTP API:\nwhale service add api 8080\n# End-to-end HTTPS passthrough (relay cannot decrypt):\nwhale service add tcp 443 --name https-site',
            },
          ],
          clientSteps: [
            {
              title: '2. Bind a local port on the client',
              description: 'Then call http://127.0.0.1:18080 (or https://127.0.0.1:8443) normally.',
              command: 'whale connect mini/api --listen 127.0.0.1:18080\n# Or for E2E HTTPS:\nwhale connect mini/https-site --listen 127.0.0.1:8443',
            },
          ],
        },
      ],
      tips: [
        'login and public modes require the hub operator to configure a web domain; otherwise web automatically falls back to private mode.',
        'Forwarded HTTP requests include X-Forwarded-For, X-Forwarded-Proto, and X-Forwarded-Host. Paths under /_whale/ are reserved by the hub.',
        'If your dev server (Vite, Next.js, Webpack) checks the Host header, allow the tunnel hostname in its config.',
      ],
    },
    {
      id: 'tcp',
      label: 'Databases / TCP',
      shortTag: 'DB · Redis · gRPC',
      title: 'Databases, Redis, gRPC & Arbitrary TCP',
      tagline:
        'Bind remote PostgreSQL, MySQL, Redis, internal gRPC endpoints, or any custom TCP service onto a local loopback port.',
      proto: 'TCP',
      modes: ['private'],
      visitor: 'whale',
      methods: [
        {
          id: 'tcp-port',
          title: 'Local loopback port forwarding',
          badge: 'TCP · private',
          summary: 'TCP services are always private and authenticated via mutual TLS device certificates.',
          flow: ['psql / GUI → 127.0.0.1:15432', 'mTLS 1.3 private tunnel', 'Local DB :5432'],
          hostSteps: [
            {
              title: '1. Expose the TCP port',
              description: 'Example for PostgreSQL (5432). Adjust for MySQL (3306), Redis (6379), or any port.',
              command: 'whale service add tcp 5432 --name db',
            },
            {
              title: '2. Optional: restrict to specific devices',
              description: 'Limit access to only the laptops that need database access.',
              command: 'whale service update db --allow laptop,office-mac',
            },
          ],
          clientSteps: [
            {
              title: '3. Open a local port',
              description: 'Omit --listen to let the OS choose an ephemeral port.',
              command: 'whale connect mini/db --listen 127.0.0.1:15432',
            },
            {
              title: '4. Connect with your database tool',
              description: 'Point psql, TablePlus, DataGrip, or DBeaver at 127.0.0.1:15432.',
              command: 'psql -h 127.0.0.1 -p 15432 -U postgres',
            },
          ],
        },
      ],
      tips: [
        'Keep database authentication enabled, and enable DB TLS if you want payload confidentiality from the relay operator.',
        'To diagnose connectivity, run whale ping mini/db on the client and whale doctor on the host.',
      ],
    },
    {
      id: 'nas',
      label: 'LAN NAS',
      shortTag: 'Homelab Gateway',
      title: 'LAN NAS, Routers & Homelab Panels',
      tagline:
        'Reach Synology, TrueNAS, Proxmox, or router admin panels without installing whale on them—proxy through any always-on Mac, Linux box, or Raspberry Pi on the same LAN.',
      proto: 'HTTP',
      modes: ['login', 'private'],
      visitor: 'either',
      methods: [
        {
          id: 'nas-lan',
          title: 'Proxy a LAN device with --allow-lan',
          badge: 'HTTP · --allow-lan',
          summary:
            'WhaleBridge blocks non-loopback targets by default. Adding --allow-lan explicitly allows RFC 1918 LAN IPs while still blocking public IPs.',
          flow: ['Browser / whale connect', 'HTTPS (login) or mTLS', 'LAN host → 192.168.1.20:5000'],
          hostSteps: [
            {
              title: '1. Expose the LAN IP from a host on the same network',
              description: 'Replace 192.168.1.20:5000 with your NAS or router IP and port.',
              command: 'whale service add nas 192.168.1.20:5000 --allow-lan',
            },
          ],
          clientSteps: [
            {
              title: '2. Open in browser (login mode) or bind locally (private)',
              description: 'If the hub has a web domain, open the URL from the console and sign in with GitHub; otherwise bind locally:',
              command: 'whale connect home/nas --listen 127.0.0.1:15000',
            },
          ],
        },
      ],
      tips: [
        'Public IP targets are always rejected; --allow-lan strictly permits private LAN addresses.',
        'Never expose NAS, router, or homelab admin panels with --mode public—always keep them login or private.',
      ],
    },
    {
      id: 'desktop',
      label: 'Remote Desktop',
      shortTag: 'RDP · VNC',
      title: 'Windows Remote Desktop (RDP) & macOS Screen Sharing (VNC)',
      tagline: 'Control your home Windows or macOS desktop remotely without ever exposing ports 3389 or 5900 to the public internet.',
      proto: 'TCP',
      modes: ['private'],
      visitor: 'whale',
      methods: [
        {
          id: 'desktop-rdp-vnc',
          title: 'Private loopback forwarding for RDP / VNC',
          badge: 'TCP · private',
          summary: 'Forward remote port 3389 or 5900 over mutual TLS to a local loopback port and connect with your native desktop viewer.',
          flow: ['RDP / Screen Sharing App', 'mTLS 1.3 private tunnel', 'Remote host :3389 / :5900'],
          hostSteps: [
            {
              title: '1. Expose RDP or VNC on the remote computer',
              description: 'Enable Remote Desktop (Windows) or Screen Sharing (macOS) in system settings first.',
              command: '# Windows RDP (port 3389):\nwhale service add rdp\n# macOS Screen Sharing / VNC (port 5900):\nwhale service add vnc',
            },
          ],
          clientSteps: [
            {
              title: '2. Bind locally and launch your viewer',
              description: 'Point Windows App / RDP at 127.0.0.1:13389, or Finder ⌘K → vnc://127.0.0.1:15900 on macOS.',
              command: '# Connect to Windows RDP:\nwhale connect win-pc/rdp --listen 127.0.0.1:13389\n# Connect to macOS VNC:\nwhale connect mini/vnc --listen 127.0.0.1:15900',
            },
          ],
        },
      ],
      tips: [
        'RDP encrypts sessions with TLS by default. Plain VNC is unencrypted—prefer macOS encrypted Screen Sharing or tunnel VNC over SSH.',
        'The Windows system service is currently experimental; in a regular terminal keep whale daemon running.',
      ],
    },
    {
      id: 'ws',
      label: 'WebSocket',
      shortTag: 'Realtime · WSS',
      title: 'WebSocket Streams & Event Services',
      tagline: 'Give external bots, dashboards, or apps a zero-install WSS secret URL, or keep streams strictly private inside your account.',
      proto: 'WebSocket',
      modes: ['link', 'private'],
      visitor: 'either',
      methods: [
        {
          id: 'ws-link',
          title: 'Secret WSS link or private forwarding',
          badge: 'WS · link / private',
          summary: 'Use link mode for apps that can only accept a wss:// URL, or keep default private mode for your own devices.',
          flow: ['WebSocket client', 'WSS /t/<secret> or mTLS', 'Local WS :9000'],
          hostSteps: [
            {
              title: '1. Expose the WebSocket port',
              description: 'Defaults to private; pass --mode link to issue a secret wss:// endpoint.',
              command: 'whale service add ws 9000 --name events --mode link\nwhale service address events',
            },
          ],
          clientSteps: [
            {
              title: '2. Connect with the WSS URL or local port',
              description: 'In link mode paste wss://<hub>/t/<secret> directly; in private mode bind locally:',
              command: 'whale connect mini/events --listen 127.0.0.1:19000',
            },
          ],
        },
      ],
      tips: [
        'Link URLs only accept WebSocket Upgrade requests—opening them directly in a regular browser returns HTTP 426 by design.',
        'If a URL ever leaks, rotate it immediately with whale service address events --renew (or via the console).',
      ],
    },
  ],
}
