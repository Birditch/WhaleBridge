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
    copy: string
    copied: string
    selected: string
    copiedCmdStatus: string
    selectedCmdStatus: string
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
      copy: '复制',
      copied: '已复制',
      selected: '已选中',
      copiedCmdStatus: '命令已复制',
      selectedCmdStatus: '浏览器不允许自动复制，命令已选中，请手动复制',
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
      copy: 'Copy',
      copied: 'Copied',
      selected: 'Selected',
      copiedCmdStatus: 'Command copied to clipboard',
      selectedCmdStatus: 'Clipboard access blocked. Command selected—press Ctrl/Cmd+C to copy.',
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
