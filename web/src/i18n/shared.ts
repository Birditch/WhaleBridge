// Minimal i18n strings shared across every page. Zero route-specific or admin copy lives here.
import type { Locale } from '@/lib/locale'

export interface SharedMessages {
  brand: {
    primary: string
    secondary: string
    full: string
    pageSuffix: string
  }
  common: {
    skipToMain: string
    loading: string
    retry: string
    retryNow: string
    refresh: string
    refreshing: string
    syncedJustNow: string
    syncedAt: (at: string) => string
    copy: string
    copied: string
    selected: string
    copiedCmdStatus: string
    selectedCmdStatus: string
    copyCsv: string
    csvCopied: string
    cancel: string
    save: string
    submitBusy: string
    show: string
    hide: string
    open: string
    manage: string
    rename: string
    pause: string
    revoke: string
    clear: string
    commandLabel: string
    copyLabel: (label: string, text: string) => string
    copiedNamed: (label: string) => string
    copyManualSelected: string
    copyManualOpenService: string
    notProvided: string
    notReported: string
    noData: string
    none: string
    unknown: string
    guideLink: string
    docsLink: string
    sourceCode: string
    themeLabel: string
    themeSystem: string
    themeLight: string
    themeDark: string
    langLabel: string
    sessionExpired: string
    secondsUnit: string
    loadMoreFailed: string
  }
  palette: {
    trigger: string
    triggerAria: string
    placeholder: string
    empty: string
    hintNav: string
    hintSelect: string
    hintClose: string
    groupPages: string
    groupActions: string
    groupPrefs: string
    switchTheme: string
    switchLang: string
  }
  builder: {
    heading: string
    lead: string
    presetAria: string
    fieldName: string
    fieldTarget: string
    fieldTargetPlaceholder: string
    fieldMode: string
    hostLabel: string
    clientLabel: string
    lanAutoNote: string
    orcaNote: string
    browserNote: string
    linkNote: string
    presets: Record<'ssh' | 'web' | 'api' | 'db' | 'orca' | 'nas' | 'rdp' | 'udp', string>
  }
  frame: {
    signInTitle: string
    signInLead: string
    signInBtn: string
    navAria: string
    consoleTitle: string
    consoleUnavailable: string
    noscript: string
    signOut: string
    meAria: (login: string) => string
    signOutFailed: (msg: string) => string
    staleTitle: string
    staleBody: (err: string, at: string) => string
    pendingErrorTitle: string
  }
  plain: {
    notFoundTitle: string
    notFoundBody: string
    openConsole: string
    backHome: string
    errorTitle: string
    errorBody: string
    reloadBtn: string
  }
}

export const SHARED_MESSAGES: Record<Locale, SharedMessages> = {
  zh: {
    brand: {
      primary: '鲸桥',
      secondary: 'WhaleBridge',
      full: '鲸桥 WhaleBridge',
      pageSuffix: ' · 鲸桥',
    },
    common: {
      skipToMain: '跳到主要内容',
      loading: '正在读取…',
      retry: '重试',
      retryNow: '立即重试',
      refresh: '刷新',
      refreshing: '同步中…',
      syncedJustNow: '已同步 · 刚刚',
      syncedAt: (at) => `已同步 · ${at}`,
      copy: '复制',
      copied: '已复制',
      selected: '已选中',
      copiedCmdStatus: '命令已复制',
      selectedCmdStatus: '浏览器不允许自动复制，命令已选中，请手动复制',
      copyCsv: '复制 CSV',
      csvCopied: 'CSV 表格已复制到剪贴板',
      cancel: '取消',
      save: '保存',
      submitBusy: '正在提交…',
      show: '显示',
      hide: '隐藏',
      open: '打开',
      manage: '管理',
      rename: '改名',
      pause: '暂停',
      revoke: '吊销',
      clear: '清空',
      commandLabel: '命令',
      copyLabel: (label, text) => `复制${label}：${text}`,
      copiedNamed: (label) => `${label}已复制`,
      copyManualSelected: '浏览器不允许自动复制，内容已选中，请手动复制。',
      copyManualOpenService: '浏览器不允许自动复制，请打开服务页面手动复制。',
      notProvided: '没有提供',
      notReported: '没有上报',
      noData: '没有数据',
      none: '没有',
      unknown: '未知',
      guideLink: '使用方法',
      docsLink: '命令与 API 说明',
      sourceCode: '源代码',
      themeLabel: '外观',
      themeSystem: '跟随系统',
      themeLight: '浅色',
      themeDark: '深色',
      langLabel: '语言',
      sessionExpired: '登录已过期，请重新登录。',
      secondsUnit: '秒',
      loadMoreFailed: '没有读到更多记录，请重试。',
    },
    palette: {
      trigger: '快速跳转',
      triggerAria: '打开快速跳转面板（快捷键 Command+K 或 Ctrl+K）',
      placeholder: '搜索设备、服务、页面或快捷操作…',
      empty: '没有找到匹配项',
      hintNav: '上下选择',
      hintSelect: '回车打开',
      hintClose: '关闭',
      groupPages: '页面导航',
      groupActions: '快捷操作',
      groupPrefs: '外观与语言',
      switchTheme: '切换外观主题（自动 / 浅色 / 深色）',
      switchLang: '切换界面语言（中文 / English）',
    },
    builder: {
      heading: '命令生成器',
      lead: '选择服务类型、端口和访问方式，自动生成可直接运行的接出与连接命令。',
      presetAria: '选择服务模板',
      fieldName: '服务名',
      fieldTarget: '本机端口或局域网地址',
      fieldTargetPlaceholder: '如 3000 或 192.168.1.20:5000',
      fieldMode: '访问方式',
      hostLabel: '1. 在提供服务的设备上运行',
      clientLabel: '2. 在另一台设备或浏览器中访问',
      lanAutoNote: '检测到局域网地址，已自动添加 --allow-lan',
      orcaNote: 'Orca 会自动检测本机服务端口，无需手动填写端口。',
      browserNote: '浏览器直接打开生成的 HTTPS 地址即可，无需安装 whale。',
      linkNote: '将生成的 WSS 密钥地址填入支持 WebSocket 的应用即可。',
      presets: {
        ssh: 'SSH',
        web: '网页应用',
        api: 'HTTP 接口',
        db: '数据库 / TCP',
        orca: 'Orca',
        nas: '局域网 NAS',
        rdp: '远程桌面',
        udp: 'UDP / 游戏',
      },
    },
    frame: {
      signInTitle: '请先登录',
      signInLead: '你还没有登录，或者登录状态已经过期。',
      signInBtn: '使用 GitHub 登录',
      navAria: '主导航',
      consoleTitle: '控制台',
      consoleUnavailable: '暂时打不开控制台',
      noscript: '控制台需要启用 JavaScript。',
      signOut: '退出',
      meAria: (login) => `你的账号 ${login}`,
      signOutFailed: (msg) => '没有退出：' + msg,
      staleTitle: '没有读到最新数据',
      staleBody: (err, at) => `${err}下面是 ${at} 的内容，稍后自动重试。`,
      pendingErrorTitle: '暂时读取不到',
    },
    plain: {
      notFoundTitle: '找不到这个页面',
      notFoundBody: '地址可能写错了，或者这个页面已经不在了。',
      openConsole: '打开控制台',
      backHome: '返回首页',
      errorTitle: '页面出错了',
      errorBody: '这个页面没能显示出来。你的设备和服务不受影响。',
      reloadBtn: '重新加载',
    },
  },
  en: {
    brand: {
      primary: 'WhaleBridge',
      secondary: '鲸桥',
      full: 'WhaleBridge',
      pageSuffix: ' · WhaleBridge',
    },
    common: {
      skipToMain: 'Skip to main content',
      loading: 'Loading…',
      retry: 'Retry',
      retryNow: 'Retry now',
      refresh: 'Refresh',
      refreshing: 'Syncing…',
      syncedJustNow: 'Synced · just now',
      syncedAt: (at) => `Synced · ${at}`,
      copy: 'Copy',
      copied: 'Copied',
      selected: 'Selected',
      copiedCmdStatus: 'Command copied to clipboard',
      selectedCmdStatus: 'Clipboard access blocked. Command selected—press Ctrl/Cmd+C to copy.',
      copyCsv: 'Copy CSV',
      csvCopied: 'CSV table copied to clipboard',
      cancel: 'Cancel',
      save: 'Save',
      submitBusy: 'Submitting…',
      show: 'Show',
      hide: 'Hide',
      open: 'Open',
      manage: 'Manage',
      rename: 'Rename',
      pause: 'Pause',
      revoke: 'Revoke',
      clear: 'Clear',
      commandLabel: 'command',
      copyLabel: (label, text) => `Copy ${label}: ${text}`,
      copiedNamed: (label) => `Copied ${label}`,
      copyManualSelected: 'Clipboard blocked. Content selected—copy it manually.',
      copyManualOpenService: 'Clipboard blocked. Open the service page to copy manually.',
      notProvided: 'Not provided',
      notReported: 'Not reported',
      noData: 'No data',
      none: 'None',
      unknown: 'Unknown',
      guideLink: 'Guide',
      docsLink: 'CLI & API guide',
      sourceCode: 'Source code',
      themeLabel: 'Theme',
      themeSystem: 'System',
      themeLight: 'Light',
      themeDark: 'Dark',
      langLabel: 'Language',
      sessionExpired: 'Session expired. Please sign in again.',
      secondsUnit: 's',
      loadMoreFailed: 'Could not load more records. Try again.',
    },
    palette: {
      trigger: 'Quick jump',
      triggerAria: 'Open quick jump palette (Command+K or Ctrl+K)',
      placeholder: 'Search devices, services, pages, or actions…',
      empty: 'No matching results',
      hintNav: 'Navigate',
      hintSelect: 'Open',
      hintClose: 'Close',
      groupPages: 'Navigation',
      groupActions: 'Quick actions',
      groupPrefs: 'Appearance & Language',
      switchTheme: 'Cycle theme (Auto / Light / Dark)',
      switchLang: 'Switch language (中文 / English)',
    },
    builder: {
      heading: 'Command builder',
      lead: 'Pick a service type, port, and access mode to generate ready-to-run host and client commands.',
      presetAria: 'Choose service preset',
      fieldName: 'Service name',
      fieldTarget: 'Local port or LAN host:port',
      fieldTargetPlaceholder: 'e.g. 3000 or 192.168.1.20:5000',
      fieldMode: 'Access mode',
      hostLabel: '1. Run on the host device',
      clientLabel: '2. Connect from another device or browser',
      lanAutoNote: 'LAN host detected — --allow-lan added automatically',
      orcaNote: 'Orca detects its local service port automatically.',
      browserNote: 'Open the generated HTTPS URL in any browser—no whale install required.',
      linkNote: 'Paste the generated WSS secret URL into any WebSocket-capable app.',
      presets: {
        ssh: 'SSH',
        web: 'Web app',
        api: 'HTTP API',
        db: 'Database / TCP',
        orca: 'Orca',
        nas: 'LAN NAS',
        rdp: 'Remote Desktop',
        udp: 'UDP / Game',
      },
    },
    frame: {
      signInTitle: 'Sign in required',
      signInLead: 'You are not signed in, or your session has expired.',
      signInBtn: 'Sign in with GitHub',
      navAria: 'Main navigation',
      consoleTitle: 'Console',
      consoleUnavailable: 'Cannot open console',
      noscript: 'The console requires JavaScript.',
      signOut: 'Sign out',
      meAria: (login) => `Your account ${login}`,
      signOutFailed: (msg) => 'Could not sign out: ' + msg,
      staleTitle: 'Showing cached data',
      staleBody: (err, at) => `${err} Displaying data from ${at}; retrying automatically.`,
      pendingErrorTitle: 'Temporarily unavailable',
    },
    plain: {
      notFoundTitle: 'Page not found',
      notFoundBody: 'The address may be mistyped, or this page no longer exists.',
      openConsole: 'Open console',
      backHome: 'Back to home',
      errorTitle: 'Something went wrong',
      errorBody: 'This page failed to render. Your devices and services are not affected.',
      reloadBtn: 'Reload page',
    },
  },
}
