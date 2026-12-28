// Landing page (/) i18n strings. Loaded exclusively by /.
import type { Locale } from '@/lib/locale'

export interface HomeMessages {
  docTitle: string
  navAria: string
  navScenarios: string
  navModes: string
  navStart: string
  navTrust: string
  navPlatforms: string
  navGuide: string
  heroBadge: string
  heroTitleA: string
  heroTitleB: string
  heroLeadBefore: string
  heroLeadAfter: string
  enterConsole: string
  signInGithub: string
  signInShort: string
  viewScenarios: string
  viewInstall: string
  inviteOnly: string
  loginNotice: Record<'denied' | 'failed' | 'unavailable', [title: string, text: string]>
  pathAria: string
  pathVisitorTitle: string
  pathVisitorSub: string
  pathHopLeft: string
  pathRelayTitle: string
  pathRelaySub: string
  pathHopRightA: string
  pathHopRightB: string
  pathDeviceTitle: string
  pathDeviceSub: string
  pathDirectBadge: string
  pathDirectDesc: string
  scenariosHeading: string
  scenariosLead: string
  scenariosTabAria: string
  scenariosHostSide: string
  scenariosClientSide: string
  scenariosFlowLabel: string
  scenariosTipsHeading: string
  scenariosExperimental: string
  scenariosVisitorNoInstall: string
  scenariosVisitorNeedsWhale: string
  scenariosVisitorEither: string
  modesHeading: string
  modesLead: string
  modesColWho: string
  modesColServices: string
  modesColNeeds: string
  modesColRelaySees: string
  modesNoWeb: string
  startHeading: string
  startLead: string
  kindsHeading: string
  kindsFooterBefore: string
  kindsFooterMiddle: string
  kindsFooterLink: string
  kindsFooterAfter: string
  guideTitle: string
  guideText: string
  guideLink: string
  trustHeading: string
  trustLead: string
  trustGuaranteeHeading: string
  trustGuaranteeItems: [string, string, [string, string, string], string, string]
  trustRelayHeading: string
  trustRelayItems: {
    all: [string, string]
    priv: [string, string]
    web: [string, string]
    link: [string, string]
    direct: [string, string]
    advice: string
  }
  platformsHeading: string
  platformsLead: string
  platformsColInstall: string
  platformsColBackground: string
  platformsPlannedLead: string
  platformsPlannedText: string
}

export const HOME_MESSAGES: Record<Locale, HomeMessages> = {
  zh: {
    docTitle: '鲸桥 WhaleBridge · 访问自己设备上的服务',
    navAria: '页面分区',
    navScenarios: '使用场景',
    navModes: '访问方式',
    navStart: '快速开始',
    navTrust: '安全边界',
    navPlatforms: '支持平台',
    navGuide: '使用方法',
    heroBadge: 'TLS 1.3 双向认证 · 只出站连接 · 零公网端口',
    heroTitleA: '不开端口，',
    heroTitleB: '安全访问你设备上的任何服务',
    heroLeadBefore: '鲸桥是一条轻量、跨平台的安全隧道。在电脑或服务器上运行 ',
    heroLeadAfter:
      '，点名接出 Orca、SSH、HTTP/HTTPS 网页与接口、数据库、NAS 或远程桌面，由你精确决定谁能访问。设备只主动向外连接中继，不需要公网 IP，也不用改路由器。',
    enterConsole: '打开控制台',
    signInGithub: '使用 GitHub 登录',
    signInShort: '登录',
    viewScenarios: '查看使用场景',
    viewInstall: '安装步骤',
    inviteOnly: '当前门户仅对受邀的 GitHub 账号开放。',
    loginNotice: {
      denied: ['这个 GitHub 账号不能登录这里', '它不在允许名单里，或者已被停用。请联系门户管理员。'],
      failed: ['登录没有完成', '和 GitHub 之间的登录中断或超时了，请重新登录。'],
      unavailable: ['这个门户还没有开通登录', '管理员还没有配置 GitHub 登录。'],
    },
    pathAria: '一次访问经过的路径',
    pathVisitorTitle: '访问者',
    pathVisitorSub: '你的另一台设备、浏览器或应用',
    pathHopLeft: 'TLS 1.3 / HTTPS / WSS',
    pathRelayTitle: '鲸桥中继',
    pathRelaySub: '核对身份与访问范围，按需转发字节',
    pathHopRightA: 'TLS 1.3 双向证书',
    pathHopRightB: '由设备主动出站',
    pathDeviceTitle: '你的设备',
    pathDeviceSub: 'whale 仅连向你点名的本机或局域网端口',
    pathDirectBadge: 'QUIC 端到端直连',
    pathDirectDesc: '同一账号的两台电脑打得通时自动直连，不经中继转发，延迟更低且不消耗中继流量',
    scenariosHeading: '常见使用场景与接入方法',
    scenariosLead:
      '按实际场景选择接入方式——从远程连接 Orca、SSH 开发调试、HTTP/HTTPS 网页与 API，到数据库、局域网 NAS 和远程桌面，一条命令即可接出。',
    scenariosTabAria: '选择使用场景',
    scenariosHostSide: '被访问的设备（服务端）',
    scenariosClientSide: '发起访问的设备（客户端）',
    scenariosFlowLabel: '数据通路',
    scenariosTipsHeading: '安全提示与注意事项',
    scenariosExperimental: '实验性',
    scenariosVisitorNoInstall: '访问端免装 whale',
    scenariosVisitorNeedsWhale: '两端需装 whale',
    scenariosVisitorEither: '免装或 mTLS 可选',
    modesHeading: '每个服务单独决定谁能访问',
    modesLead: '放宽访问范围只能在提供服务的那台设备上操作；网页控制台和 API 密钥只能查看、暂停、换地址或收紧。',
    modesColWho: '谁能访问',
    modesColServices: '适用协议',
    modesColNeeds: '访问者需要什么',
    modesColRelaySees: '中继可见范围',
    modesNoWeb: '当前门户暂未启用网页访问域名，因此暂不提供“登录后访问”和“公开”模式。',
    startHeading: '三步快速开始',
    startLead: '在提供服务的那台设备上操作，安装无需管理员权限。',
    kindsHeading: '常用模板速查',
    kindsFooterBefore: '运行 ',
    kindsFooterMiddle: ' 可列出全部内置模板。脚本自动化和 AI 助手请看 ',
    kindsFooterLink: '命令与 API 说明',
    kindsFooterAfter: '。',
    guideTitle: '接下来怎么用？',
    guideText: '怎么从另一台设备访问、怎么改谁能访问、怎么更新和卸载，都在使用方法里，一步一步写好了。',
    guideLink: '看使用方法',
    trustHeading: '清晰坦诚的安全边界',
    trustLead:
      '流量一般经由中继转发；你自己的两台电脑打得通时会直接相连，那时数据不经过中继。鲸桥本身不提供端到端加密。了解每一层的保障与可见性，按需搭配应用层加密。',
    trustGuaranteeHeading: '由鲸桥保证',
    trustGuaranteeItems: [
      '设备只主动向外连接，不监听任何公网端口，无需路由器端口映射。',
      '设备与中继之间全程使用 TLS 1.3 双向证书认证；设备私钥在本机生成，永不离开设备。',
      ['一个服务只固定通向你写明的一个目标：默认仅限本机，接局域网须显式加 ', '--allow-lan', '，公网目标一律拒绝。'],
      '目标地址与端口只保存在设备上，门户和中继无法改写，也无法指挥设备连接别处。',
      '随时可在控制台暂停服务、轮换访问地址或吊销丢失设备的密钥，已有连接立即断开。',
    ],
    trustRelayHeading: '中继能看到什么',
    trustRelayItems: {
      all: ['所有服务：', '设备与服务名称、连接时间、来源 IP 和转发流量计数。'],
      priv: [
        '私有服务：',
        '中继原样转发字节，不解析内容；但 TLS 在中继站终止再重加密，明文协议在技术上可被中继读取。SSH、HTTPS 等自带加密的协议不受影响。',
      ],
      web: ['登录后访问、公开：', 'HTTPS 在中继处终止，中继以反向代理方式处理明文 HTTP 请求与应答。'],
      link: ['凭地址访问：', '同样在中继处解开 WSS TLS，应用自身需负责连接认证与端到端加密（如 Orca）。'],
      direct: [
        '直连：',
        '用 whale connect 连接时，两台电脑打得通就直接相连，数据不经过中继，中继只知道它们连上了；打不通照旧经中继。两台电脑凭门户签发的证书互相确认，所以这不是防备门户运营者的办法。',
      ],
      advice: '若不希望中继运营者看到明文内容，请使用私有模式并启用应用自身加密（SSH / HTTPS / TLS），或自建中继。',
    },
    platformsHeading: '支持的平台',
    platformsLead: '所有桌面与服务器系统均同时提供 amd64 与 arm64 构建。',
    platformsColInstall: '安装方式',
    platformsColBackground: '后台运行',
    platformsPlannedLead: '计划中，暂未实现：',
    platformsPlannedText: '到中继的连接改用 QUIC。',
  },
  en: {
    docTitle: 'WhaleBridge · Access services on your own devices',
    navAria: 'Page sections',
    navScenarios: 'Scenarios',
    navModes: 'Access modes',
    navStart: 'Quick start',
    navTrust: 'Security',
    navPlatforms: 'Platforms',
    navGuide: 'Guide',
    heroBadge: 'Mutual TLS 1.3 · Outbound-only · Zero open ports',
    heroTitleA: 'Zero open ports.',
    heroTitleB: 'Reach any service on your devices.',
    heroLeadBefore: 'WhaleBridge is a lightweight, cross-platform secure tunnel. Run ',
    heroLeadAfter:
      ' on your Mac, Linux, or Windows machine to expose Orca, SSH, HTTP/HTTPS apps & APIs, databases, LAN NAS panels, or remote desktops—and control exactly who can connect. Outbound-only to the relay; no public IP or router changes required.',
    enterConsole: 'Open console',
    signInGithub: 'Sign in with GitHub',
    signInShort: 'Sign in',
    viewScenarios: 'Usage scenarios',
    viewInstall: 'Install steps',
    inviteOnly: 'This hub is currently open to invited GitHub accounts only.',
    loginNotice: {
      denied: [
        'This GitHub account cannot sign in here',
        'It is not on this hub’s allowlist or has been disabled. Contact the hub administrator.',
      ],
      failed: ['Sign-in did not complete', 'The GitHub login was interrupted or timed out. Please try again.'],
      unavailable: ['Sign-in is not enabled on this hub', 'The administrator has not configured GitHub OAuth yet.'],
    },
    pathAria: 'Connection path',
    pathVisitorTitle: 'Visitor',
    pathVisitorSub: 'Another device, browser, or app',
    pathHopLeft: 'TLS 1.3 / HTTPS / WSS',
    pathRelayTitle: 'WhaleBridge Relay',
    pathRelaySub: 'Verifies identity & access rules, forwards streams',
    pathHopRightA: 'Mutual TLS 1.3',
    pathHopRightB: 'Outbound from device',
    pathDeviceTitle: 'Your device',
    pathDeviceSub: 'whale connects only to the local or LAN port you named',
    pathDirectBadge: 'Direct QUIC bypass',
    pathDirectDesc: 'When two of your own computers can reach each other, traffic flows directly over QUIC with lower latency and zero relay quota',
    scenariosHeading: 'Usage scenarios & how to connect',
    scenariosLead:
      'Step-by-step guides for real workflows—remote Orca coding, SSH & Remote-SSH editors, HTTP/HTTPS web apps & APIs, databases, LAN NAS panels, and remote desktops.',
    scenariosTabAria: 'Choose a usage scenario',
    scenariosHostSide: 'Host device (offering the service)',
    scenariosClientSide: 'Connecting device (visitor)',
    scenariosFlowLabel: 'Traffic path',
    scenariosTipsHeading: 'Security & operational notes',
    scenariosExperimental: 'Experimental',
    scenariosVisitorNoInstall: 'No install on visitor',
    scenariosVisitorNeedsWhale: 'whale on both sides',
    scenariosVisitorEither: 'No-install or mTLS',
    modesHeading: 'Per-service access control',
    modesLead:
      'Widening access can only be done on the device offering the service. The web console and API keys can only view, pause, rotate addresses, or tighten access.',
    modesColWho: 'Who can connect',
    modesColServices: 'Protocols',
    modesColNeeds: 'What the visitor needs',
    modesColRelaySees: 'What the relay sees',
    modesNoWeb: 'This hub does not have a web domain configured, so “Login” and “Public” modes are currently unavailable.',
    startHeading: 'Get started in 3 steps',
    startLead: 'Run on the device offering the service. No administrator privileges required.',
    kindsHeading: 'Built-in service templates',
    kindsFooterBefore: 'Run ',
    kindsFooterMiddle: ' to list all templates. For scripts and AI assistants, see the ',
    kindsFooterLink: 'CLI & API guide',
    kindsFooterAfter: '.',
    guideTitle: 'What comes next?',
    guideText: 'How to reach a service from another device, change who can reach it, update and uninstall: the guide has it all, step by step.',
    guideLink: 'Read the guide',
    trustHeading: 'Clear, honest security boundaries',
    trustLead:
      'Traffic normally travels through the relay; two of your own computers connect directly when they can reach each other, and then their data does not pass through it. WhaleBridge itself does not provide end-to-end encryption—pair it with app-level encryption when needed.',
    trustGuaranteeHeading: 'Guaranteed by WhaleBridge',
    trustGuaranteeItems: [
      'Devices only make outbound connections—no public listening ports and no router port forwarding.',
      'Device-to-relay links use mutual TLS 1.3 certificates. Private keys are generated locally and never leave the device.',
      [
        'Each service points to a single fixed target: loopback only by default, LAN targets require explicit ',
        '--allow-lan',
        ', and public IPs are always refused.',
      ],
      'Target addresses and ports are stored only on the device. Neither visitors nor the hub can redirect it elsewhere.',
      'Pause services, rotate addresses, or revoke a lost device’s key at any time—active connections drop immediately.',
    ],
    trustRelayHeading: 'What the relay can see',
    trustRelayItems: {
      all: ['All services: ', 'Device & service names, connection times, source IPs, and traffic volume.'],
      priv: [
        'Private services: ',
        'Forwarded as raw bytes without inspection, though TLS terminates and re-encrypts at the relay. Protocols with their own encryption (SSH, HTTPS) remain opaque.',
      ],
      web: ['Login & Public: ', 'HTTPS terminates at the relay, which proxies plaintext HTTP requests and responses like any reverse proxy.'],
      link: ['Link (WSS): ', 'WSS TLS terminates at the relay; the application should authenticate peers and encrypt sensitive payloads (as Orca does).'],
      direct: [
        'Direct connections: ',
        'With whale connect, two computers that can reach each other connect directly: the data does not pass through the relay, which only knows that they are connected. Otherwise it goes through the relay as before. The two computers recognise each other by certificates the hub issued, so this is no protection against the hub’s operator.',
      ],
      advice: 'When the relay operator must not read plaintext, use private mode with application encryption (SSH / HTTPS / TLS) or self-host your relay.',
    },
    platformsHeading: 'Supported platforms',
    platformsLead: 'Both amd64 and arm64 builds are provided across platforms.',
    platformsColInstall: 'Installation',
    platformsColBackground: 'Background service',
    platformsPlannedLead: 'Planned, not yet implemented: ',
    platformsPlannedText: 'QUIC transport to the relay.',
  },
}
