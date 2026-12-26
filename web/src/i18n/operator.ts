// Operator / Hub Admin (/admin) i18n strings. Loaded EXCLUSIVELY by /admin.
// Never imported by /, /app, /link, or /404.
import type { Locale } from '@/lib/locale'

export interface OperatorMessages {
  pageTitle: string
  roleBadge: string
  backToConsole: string
  notAllowedDocTitle: string
  bannerNote: string
  navAria: string
  tabs: { overview: string; users: string; devices: string; audit: string }
  gateTitle: string
  gateBody: string
  overviewSub: (since: string) => string
  kpiOnlineDevices: string
  kpiReachableServices: string
  kpiReachableSub: (online: string, known: string) => string
  kpiActiveStreams: string
  kpiActiveStreamsSub: (waiting: string) => string
  kpiSlotCapacity: string
  kpiSlotAria: string
  partTraffic: string
  partStability: string
  factTotalStreams: string
  factToDevices: string
  factFromDevices: string
  factWaiting: string
  factQueueTimeouts: string
  factMeanSetup: string
  factConnectedServices: string
  factConnectedServicesMore: string
  factMeanRtt: string
  factAnomalies: string
  factAnomaliesMore: string
  factReconnects: string
  factFailovers: string
  factTlsHandshakes: string
  factTlsResumed: (n: string) => string
  searchUsersPlaceholder: string
  searchDevicesPlaceholder: string
  searchAuditPlaceholder: string
  filterAll: string
  filterActive: string
  filterDisabled: string
  filterOverQuota: string
  filterOnline: string
  filterOffline: string
  filterVacant: string
  filterCatAuth: string
  filterCatDevice: string
  filterCatService: string
  filterCatKey: string
  filterCatUser: string
  noMatchingRows: string
  usersSub: (shown: string, total: string) => string
  usersColUser: string
  usersColResources: string
  usersColTraffic: (period: string) => string
  usersColActivity: string
  usersColActions: string
  usersDisabledTag: string
  usersResources: (devices: string, services: string) => string
  usersKeysCount: (keys: string) => string
  usersQuotaExhausted: string
  usersQuotaLimit: (q: string) => string
  usersFirstLogin: (d: string) => string
  usersSelf: string
  usersEnableBtn: string
  usersDisableBtn: string
  usersEnableAria: (login: string) => string
  usersDisableAria: (login: string) => string
  dlgEnableUserTitle: (login: string) => string
  dlgEnableUserPoints: [string, string]
  dlgEnableUserYes: string
  dlgDisableUserTitle: (login: string) => string
  dlgDisableUserPoints: (devices: number, services: number) => [string, string, string]
  dlgDisableUserYes: string
  toastUserDisabled: (login: string) => string
  toastUserEnabled: (login: string) => string
  devicesSub: (shown: string, total: string) => string
  devicesColDevice: string
  devicesColUser: string
  devicesColState: string
  devicesColSystem: string
  devicesColServices: string
  devicesServicesCount: (total: number, ready: number) => string
  devicesPublicCount: (open: number) => string
  devicesEmptyTitle: string
  devicesEmptyBody: string
  auditSub: (shown: string, total: string) => string
  auditColAction: string
  auditColUser: string
  auditColSubject: string
  auditColOrigin: string
  auditColTime: string
  auditLoadMore: string
  auditLoadMoreFailed: string
  auditEmptyTitle: string
  auditEmptyBody: string
  auditActions: Record<string, string>
}

export const OPERATOR_MESSAGES: Record<Locale, OperatorMessages> = {
  zh: {
    pageTitle: '门户管理',
    roleBadge: '管理后台',
    backToConsole: '个人控制台',
    notAllowedDocTitle: '无权访问',
    bannerNote: '当前处于管理员视图，操作会影响全站用户。管理员不可查看用户服务的对外访问地址。',
    navAria: '管理后台导航',
    tabs: { overview: '运行概览', users: '用户管理', devices: '全部设备', audit: '审计日志' },
    gateTitle: '无权访问管理后台',
    gateBody: '当前账号没有管理员权限。请返回个人控制台管理你自己的设备与服务。',
    overviewSub: (since) => `统计周期自 ${since} 起，仅展示服务运行与转发指标。`,
    kpiOnlineDevices: '在线设备',
    kpiReachableServices: '可访问服务',
    kpiReachableSub: (online, known) => `已连上 ${online} / 共 ${known}`,
    kpiActiveStreams: '进行中的连接',
    kpiActiveStreamsSub: (waiting) => `当前排队 ${waiting}`,
    kpiSlotCapacity: '设备通道占用',
    kpiSlotAria: '设备通道占用率',
    partTraffic: '连接与流量',
    partStability: '连通性与稳定性',
    factTotalStreams: '累计连接',
    factToDevices: '发往设备',
    factFromDevices: '来自设备',
    factWaiting: '排队请求',
    factQueueTimeouts: '排队超时',
    factMeanSetup: '平均建立耗时',
    factConnectedServices: '已连接服务',
    factConnectedServicesMore: '分母为本周期出现过的服务',
    factMeanRtt: '平均往返延迟',
    factAnomalies: '异常事件',
    factAnomaliesMore: '排查详情见服务端运行日志',
    factReconnects: '设备重连',
    factFailovers: '通道故障切换',
    factTlsHandshakes: 'TLS 握手',
    factTlsResumed: (n) => `其中会话恢复 ${n}`,
    searchUsersPlaceholder: '搜索用户名、昵称或 ID…',
    searchDevicesPlaceholder: '搜索设备名、ID、所属用户或系统…',
    searchAuditPlaceholder: '搜索操作人、对象、来源 IP 或事件…',
    filterAll: '全部',
    filterActive: '正常',
    filterDisabled: '已停用',
    filterOverQuota: '超额',
    filterOnline: '在线',
    filterOffline: '离线',
    filterVacant: '待登录',
    filterCatAuth: '登录',
    filterCatDevice: '设备',
    filterCatService: '服务',
    filterCatKey: '密钥',
    filterCatUser: '账号管理',
    noMatchingRows: '没有符合筛选条件的记录。',
    usersSub: (shown, total) => (shown === total ? `共 ${total} 个账号。` : `显示 ${shown} / 共 ${total} 个账号。`),
    usersColUser: '用户',
    usersColResources: '设备与服务',
    usersColTraffic: (period) => `${period} 流量`,
    usersColActivity: '最近活动',
    usersColActions: '操作',
    usersDisabledTag: '已停用',
    usersResources: (devices, services) => `${devices} 台设备，${services} 个服务`,
    usersKeysCount: (keys) => `${keys} 把密钥`,
    usersQuotaExhausted: '额度已用完',
    usersQuotaLimit: (q) => `额度 ${q}`,
    usersFirstLogin: (d) => `首次登录 ${d}`,
    usersSelf: '当前账号',
    usersEnableBtn: '恢复',
    usersDisableBtn: '停用',
    usersEnableAria: (login) => '恢复用户 ' + login,
    usersDisableAria: (login) => '停用用户 ' + login,
    dlgEnableUserTitle: (login) => `恢复用户 ${login}？`,
    dlgEnableUserPoints: ['可以重新登录网页，原来的 API 密钥恢复可用。', '设备会自动重新连接。'],
    dlgEnableUserYes: '恢复用户',
    dlgDisableUserTitle: (login) => `停用用户 ${login}？`,
    dlgDisableUserPoints: (devices, services) => [
      '网页登录和已放行的服务会话立即失效，API 密钥停止工作。',
      `${devices} 台设备和 ${services} 个服务全部断开。`,
      '所有数据保留，可以随时恢复。',
    ],
    dlgDisableUserYes: '停用用户',
    toastUserDisabled: (login) => `已停用 ${login}`,
    toastUserEnabled: (login) => `已恢复 ${login}`,
    devicesSub: (shown, total) =>
      (shown === total ? `共 ${total} 台设备` : `显示 ${shown} / 共 ${total} 台设备`) + '（只读视图，不展示服务访问地址）。',
    devicesColDevice: '设备',
    devicesColUser: '所属用户',
    devicesColState: '状态',
    devicesColSystem: '系统与版本',
    devicesColServices: '服务',
    devicesServicesCount: (total, ready) => `${total} 个，${ready} 个就绪`,
    devicesPublicCount: (open) => `${open} 个公开`,
    devicesEmptyTitle: '还没有设备',
    devicesEmptyBody: '用户登录设备后会显示在这里。',
    auditSub: (shown, total) =>
      (shown === total ? `最近 ${total} 条记录` : `筛选出 ${shown} / 最近 ${total} 条记录`) + '，保留 180 天。',
    auditColAction: '操作',
    auditColUser: '操作人',
    auditColSubject: '对象',
    auditColOrigin: '来源 IP',
    auditColTime: '时间',
    auditLoadMore: '加载最近 500 条',
    auditLoadMoreFailed: '没有读到更多记录，请重试。',
    auditEmptyTitle: '还没有记录',
    auditEmptyBody: '登录、设备登记与服务变更会记录在这里。',
    auditActions: {
      'device.enrol': '设备登录',
      'device.replace': '设备被接替',
      'device.rename': '设备改名',
      'device.revoke': '吊销设备密钥',
      'device.delete': '移除设备',
      'device.leave': '设备自行注销',
      'device.renew': '设备证书续期',
      'service.add': '添加服务',
      'service.public': '公开服务',
      'service.rename': '服务改名',
      'service.allow': '修改设备名单',
      'service.pause': '暂停服务',
      'service.resume': '恢复服务',
      'service.delete': '删除服务',
      'service.readdress': '更换服务地址',
      'service.mode.private': '服务改为私有',
      'service.mode.login': '服务改为登录后访问',
      'service.mode.link': '服务改为凭地址访问',
      'service.mode.public': '服务改为公开',
      'cli.approve': '批准设备登录',
      'cli.refuse': '拒绝设备登录',
      'key.create': '创建 API 密钥',
      'key.delete': '吊销 API 密钥',
      'user.disable': '停用用户',
      'user.enable': '恢复用户',
      'login.denied': '网页登录被拒绝',
      login: '登录网页',
      logout: '退出网页',
    },
  },
  en: {
    pageTitle: 'Hub Admin',
    roleBadge: 'Admin',
    backToConsole: 'My Console',
    notAllowedDocTitle: 'Access denied',
    bannerNote: 'Privileged administrator view affecting all accounts. Service access URLs remain hidden from operators.',
    navAria: 'Admin navigation',
    tabs: { overview: 'Overview', users: 'Users', devices: 'All Devices', audit: 'Audit Log' },
    gateTitle: 'Administrator access required',
    gateBody: 'Your account does not have administrator privileges. Return to your personal console to manage your devices and services.',
    overviewSub: (since) => `Counters since ${since}. Operational relay telemetry only.`,
    kpiOnlineDevices: 'Online devices',
    kpiReachableServices: 'Reachable services',
    kpiReachableSub: (online, known) => `${online} connected / ${known} known`,
    kpiActiveStreams: 'Active streams',
    kpiActiveStreamsSub: (waiting) => `${waiting} queued`,
    kpiSlotCapacity: 'Slot capacity',
    kpiSlotAria: 'Relay slot utilization',
    partTraffic: 'Traffic & Queue',
    partStability: 'Connectivity & Stability',
    factTotalStreams: 'Total streams',
    factToDevices: 'Sent to devices',
    factFromDevices: 'From devices',
    factWaiting: 'Queued requests',
    factQueueTimeouts: 'Queue timeouts',
    factMeanSetup: 'Mean setup latency',
    factConnectedServices: 'Connected services',
    factConnectedServicesMore: 'Denominator is services observed this run',
    factMeanRtt: 'Mean RTT',
    factAnomalies: 'Anomalies',
    factAnomaliesMore: 'Inspect server event logs for details',
    factReconnects: 'Reconnects',
    factFailovers: 'Slot failovers',
    factTlsHandshakes: 'TLS handshakes',
    factTlsResumed: (n) => `${n} resumed`,
    searchUsersPlaceholder: 'Filter by login, name, or ID…',
    searchDevicesPlaceholder: 'Filter by device name, ID, owner, or platform…',
    searchAuditPlaceholder: 'Filter by actor, subject, IP, or action…',
    filterAll: 'All',
    filterActive: 'Active',
    filterDisabled: 'Disabled',
    filterOverQuota: 'Over quota',
    filterOnline: 'Online',
    filterOffline: 'Offline',
    filterVacant: 'Vacant',
    filterCatAuth: 'Auth',
    filterCatDevice: 'Devices',
    filterCatService: 'Services',
    filterCatKey: 'Keys',
    filterCatUser: 'Users',
    noMatchingRows: 'No entries match the current filter.',
    usersSub: (shown, total) => (shown === total ? `${total} account(s).` : `Showing ${shown} of ${total} account(s).`),
    usersColUser: 'User',
    usersColResources: 'Devices & Services',
    usersColTraffic: (period) => `${period} traffic`,
    usersColActivity: 'Last active',
    usersColActions: 'Actions',
    usersDisabledTag: 'Disabled',
    usersResources: (devices, services) => `${devices} devices, ${services} services`,
    usersKeysCount: (keys) => `${keys} keys`,
    usersQuotaExhausted: 'Quota reached',
    usersQuotaLimit: (q) => `Quota ${q}`,
    usersFirstLogin: (d) => `Joined ${d}`,
    usersSelf: 'Current account',
    usersEnableBtn: 'Enable',
    usersDisableBtn: 'Disable',
    usersEnableAria: (login) => `Enable user ${login}`,
    usersDisableAria: (login) => `Disable user ${login}`,
    dlgEnableUserTitle: (login) => `Enable user ${login}?`,
    dlgEnableUserPoints: ['Web sign-in and existing API keys will work again.', 'Devices will reconnect automatically.'],
    dlgEnableUserYes: 'Enable user',
    dlgDisableUserTitle: (login) => `Disable user ${login}?`,
    dlgDisableUserPoints: (devices, services) => [
      'Web sessions, web service passes, and API keys are invalidated immediately.',
      `All ${devices} device(s) and ${services} service(s) disconnect.`,
      'Data is preserved and the account can be re-enabled anytime.',
    ],
    dlgDisableUserYes: 'Disable user',
    toastUserDisabled: (login) => `Disabled ${login}`,
    toastUserEnabled: (login) => `Enabled ${login}`,
    devicesSub: (shown, total) =>
      (shown === total ? `${total} device(s)` : `Showing ${shown} of ${total} device(s)`) +
      ' (read-only; service URLs are hidden from admins).',
    devicesColDevice: 'Device',
    devicesColUser: 'Owner',
    devicesColState: 'Status',
    devicesColSystem: 'Platform',
    devicesColServices: 'Services',
    devicesServicesCount: (total, ready) => `${total} total, ${ready} ready`,
    devicesPublicCount: (open) => `${open} public`,
    devicesEmptyTitle: 'No devices yet',
    devicesEmptyBody: 'Devices will appear here after users sign them in.',
    auditSub: (shown, total) =>
      (shown === total ? `Latest ${total} entries` : `Showing ${shown} of ${total} entries`) + '. Retained for 180 days.',
    auditColAction: 'Action',
    auditColUser: 'Actor',
    auditColSubject: 'Subject',
    auditColOrigin: 'Source IP',
    auditColTime: 'Time',
    auditLoadMore: 'Load latest 500 entries',
    auditLoadMoreFailed: 'Could not load more entries. Please retry.',
    auditEmptyTitle: 'No audit entries yet',
    auditEmptyBody: 'Sign-ins, enrollments, and service changes are recorded here.',
    auditActions: {
      'device.enrol': 'Device enrolled',
      'device.replace': 'Device replaced',
      'device.rename': 'Device renamed',
      'device.revoke': 'Device key revoked',
      'device.delete': 'Device removed',
      'device.leave': 'Device signed out',
      'device.renew': 'Device cert renewed',
      'service.add': 'Service added',
      'service.public': 'Service made public',
      'service.rename': 'Service renamed',
      'service.allow': 'Allowlist changed',
      'service.pause': 'Service paused',
      'service.resume': 'Service resumed',
      'service.delete': 'Service deleted',
      'service.readdress': 'Service URL rotated',
      'service.mode.private': 'Mode set to private',
      'service.mode.login': 'Mode set to login',
      'service.mode.link': 'Mode set to link',
      'service.mode.public': 'Mode set to public',
      'cli.approve': 'CLI login approved',
      'cli.refuse': 'CLI login refused',
      'key.create': 'API key created',
      'key.delete': 'API key revoked',
      'user.disable': 'User disabled',
      'user.enable': 'User enabled',
      'login.denied': 'Web login denied',
      login: 'Web sign-in',
      logout: 'Web sign-out',
    },
  },
}
