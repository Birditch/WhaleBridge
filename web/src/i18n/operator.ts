// Operator / Hub Admin (/admin) i18n strings. Loaded EXCLUSIVELY by /admin.
// Never imported by /, /app, /link, or /404.
import type { Limit } from '@/lib/billing'
import type { Locale } from '@/lib/locale'

export interface OperatorMessages {
  pageTitle: string
  roleBadge: string
  backToConsole: string
  notAllowedDocTitle: string
  bannerNote: string
  navAria: string
  tabs: { overview: string; traffic: string; users: string; orders: string; devices: string; audit: string }
  gateTitle: string
  gateBody: string
  kpiActiveStreams: string
  kpiActiveStreamsSub: (waiting: string) => string
  kpiSlotCapacity: string
  kpiSlotSub: (percent: number) => string
  kpiSlotAria: string
  partTraffic: string
  partStability: string
  factTotalStreams: string
  factToDevices: string
  factFromDevices: string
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
  factTlsResumedRate: (n: string, percent: number) => string
  searchUsersPlaceholder: string
  searchOrdersPlaceholder: string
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
  filterCatOrder: string
  noMatchingRows: string
  usersSub: (shown: string, total: string) => string
  usersColUser: string
  usersColPlan: string
  usersColResources: string
  usersColTraffic: (period: string) => string
  usersColActivity: string
  usersColActions: string
  usersDisabledTag: string
  usersResources: (devices: string, services: string) => string
  usersKeysCount: (keys: string) => string
  usersQuotaExhausted: string
  usersQuotaLimit: (q: string) => string
  usersQuotaNone: string
  usersOnPacks: (q: string) => string
  usersSpare: (left: string) => string
  usersNoPlan: string
  usersPlanUntil: (date: string) => string
  usersPlanForGood: string
  usersLapsed: (id: string, name?: string) => string
  usersOwn: string
  usersExtraDevices: (n: string) => string
  usersNote: (note: string) => string
  usersAdjustBtn: string
  usersAdjustAria: (login: string) => string
  usersPacksBtn: string
  usersPacksAria: (login: string) => string
  usersDevicePacksBtn: string
  usersDevicePacksAria: (login: string) => string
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
  adjustTitle: (login: string) => string
  adjustPlan: string
  adjustPlanAsIs: (why: string) => string
  adjustEnding: string
  adjustEndingDay: string
  adjustEndingNever: string
  adjustUntil: string
  adjustUntilMissing: string
  adjustUntilPast: string
  adjustLimits: string
  adjustLimitsNote: string
  adjustByPlan: string
  adjustInGib: (name: string) => string
  adjustInMibs: (name: string) => string
  adjustWrong: Record<Limit, string>
  adjustNote: string
  adjustNoteNote: string
  toastAdjusted: (login: string) => string
  packsTitle: (login: string) => string
  packsNone: string
  packLeft: (left: string, all: string) => string
  packUsedUp: (all: string) => string
  packUntil: (date: string) => string
  packFromAdmin: string
  packFromOrder: (id: string) => string
  givePackHeading: string
  givePackMore: string
  givePackNote: string
  givePackSize: string
  givePackDays: string
  givePackBtn: string
  givePackSizeWrong: string
  givePackDaysWrong: string
  toastPackGiven: (login: string, size: string) => string
  takePackBtn: string
  takePackAria: (size: string, date: string) => string
  takePackTitle: (login: string, size: string) => string
  takePackLeft: (left: string) => string
  takePackPaid: (order: string) => string
  takePackPoints: [string, string]
  toastPackTaken: (login: string) => string
  devicePacksTitle: (login: string) => string
  devicePacksNone: string
  devicePackCount: (n: string) => string
  giveDevicePackHeading: string
  giveDevicePackMore: string
  giveDevicePackNote: string
  giveDevicePackCount: string
  giveDevicePackDays: string
  giveDevicePackBtn: string
  giveDevicePackCountWrong: string
  giveDevicePackDaysWrong: string
  toastDevicePackGiven: (login: string, count: string) => string
  takeDevicePackBtn: string
  takeDevicePackAria: (count: string, date: string) => string
  takeDevicePackTitle: (login: string, count: string) => string
  takeDevicePackPaid: (order: string) => string
  takeDevicePackPoints: [string, string]
  toastDevicePackTaken: (login: string) => string
  ordersSub: (shown: string, total: string) => string
  ordersStatTotal: string
  ordersStatPaid: string
  ordersStatPending: string
  ordersStatCancelled: string
  ordersStatPaidSub: (revenue: string) => string
  ordersColWhat: string
  ordersColUser: string
  ordersColAmount: string
  ordersColState: string
  ordersColTime: string
  ordersColTrade: string
  ordersPack: (size: string, days: number) => string
  ordersDevices: (count: string, days: number) => string
  ordersPaidAt: (at: string) => string
  ordersLoadMore: string
  ordersEmptyTitle: string
  ordersEmptyBody: string
  devicesSub: (shown: string, total: string) => string
  devicesStatOnline: string
  devicesStatOffline: string
  devicesStatVacant: string
  devicesStatReady: string
  devicesColDevice: string
  devicesColUser: string
  devicesColState: string
  devicesColSystem: string
  devicesColServices: string
  devicesServicesCount: (total: number, ready: number) => string
  devicesPublicCount: (open: number) => string
  devicesEmptyTitle: string
  devicesEmptyBody: string
  lookupTitle: string
  lookupPlaceholder: string
  lookupBtn: string
  lookupNote: string
  lookupNothing: string
  lookupService: string
  lookupDevice: string
  lookupAccount: string
  lookupOn: string
  lookupOf: string
  accountMissing: string
  accountMissingBody: (id: string) => string
  accountPlan: string
  accountLimits: string
  accountOwn: string
  accountDevicePacks: string
  accountTrafficPacks: string
  accountDevices: string
  accountNoDevices: string
  timelineLead: string
  timelineDone: string
  timelineHappened: string
  timelineWho: string
  timelineSelf: string
  export: string
  exportHas: string
  exportHasNot: string
  exportBtn: string
  deviceOf: string
  deviceMissing: string
  deviceMissingBody: string
  deviceRtt: string
  deviceJoined: string
  deviceCert: string
  deviceId: string
  deviceNoServices: string
  serviceColWho: string
  serviceColMoved: string
  statAccounts: string
  statAccountsValue: (n: string) => string
  statAccountsSub: (active: string, disabled: number) => string
  statDevices: string
  statDevicesValue: (online: string) => string
  statDevicesSub: (total: string, ready: string) => string
  statTrafficMore: string
  statTodo: string
  statTodoNone: string
  statTodoNoneSub: string
  statTodoCount: (n: string) => string
  statTodoSub: string
  todoRelay: string
  todoQuota: string
  todoLapsed: string
  todoSlots: (percent: number) => string
  todoWaiting: (n: number) => string
  todoMore: (n: string) => string
  topTitle: (period: string) => string
  topNone: string
  topAll: string
  recentTitle: string
  recentNone: string
  recentAll: string
  recentBy: string
  partNow: string
  runtimeLead: (since: string) => string
  userTabsAria: string
  userTabs: { overview: string; devices: string; events: string; more: string }
  seenTabsAria: string
  seenTabs: { overview: string; machine: string; events: string }
  deviceIdentity: string
  sortAria: string
  sortUsers: { seen: string; traffic: string; devices: string; created: string; name: string }
  sortDevices: { online: string; name: string; owner: string; seen: string }
  auditSub: (shown: string, total: string) => string
  auditColAction: string
  auditColUser: string
  auditColSubject: string
  auditColOrigin: string
  auditColTime: string
  auditLoadMore: string
  auditEmptyTitle: string
  auditEmptyBody: string
  auditExtraDevices: (n: string) => string
  paletteGroupNav: string
  paletteGroupUsers: string
  paletteGroupDevices: string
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
    tabs: { overview: '概览', traffic: '流量', users: '用户管理', orders: '订单', devices: '全部设备', audit: '审计日志' },
    gateTitle: '无权访问管理后台',
    gateBody: '当前账号没有管理员权限。请返回个人控制台管理你自己的设备与服务。',
    kpiActiveStreams: '进行中的连接',
    kpiActiveStreamsSub: (waiting) => `当前排队 ${waiting}`,
    kpiSlotCapacity: '设备通道占用',
    kpiSlotSub: (percent) => `通道利用率 ${percent}%`,
    kpiSlotAria: '设备通道占用率',
    partTraffic: '连接与流量',
    partStability: '连通性与稳定性',
    factTotalStreams: '累计连接',
    factToDevices: '发往设备',
    factFromDevices: '来自设备',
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
    factTlsResumedRate: (n, percent) => `其中会话恢复 ${n}（${percent}%）`,
    searchUsersPlaceholder: '搜索用户名、昵称、备注或 ID…',
    searchOrdersPlaceholder: '搜索用户名、买了什么、订单号或交易号…',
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
    filterCatOrder: '订单',
    noMatchingRows: '没有符合筛选条件的记录。',
    usersSub: (shown, total) => (shown === total ? `共 ${total} 个账号。` : `显示 ${shown} / 共 ${total} 个账号。`),
    usersColUser: '用户',
    usersColPlan: '套餐与额度',
    usersColResources: '设备与服务',
    usersColTraffic: (period) => `${period} 流量`,
    usersColActivity: '最近活动',
    usersColActions: '操作',
    usersDisabledTag: '已停用',
    usersResources: (devices, services) => `${devices} 台设备，${services} 个服务`,
    usersKeysCount: (keys) => `${keys} 把密钥`,
    usersQuotaExhausted: '额度已用完',
    usersQuotaLimit: (q) => `额度 ${q}`,
    usersQuotaNone: '额度不限',
    usersOnPacks: (q) => `额度 ${q} 已用完，在用流量包`,
    usersSpare: (left) => `流量包还剩 ${left}`,
    usersNoPlan: '没有套餐',
    usersPlanUntil: (date) => `到 ${date} 为止`,
    usersPlanForGood: '长期',
    usersLapsed: (id, name) => (name ? `“${name}”已经到期` : `hub.yaml 里没有“${id}”这个套餐`),
    usersOwn: '单独设了额度',
    usersExtraDevices: (n) => `+${n} 台扩容`,
    usersNote: (note) => `备注：${note}`,
    usersAdjustBtn: '调整',
    usersAdjustAria: (login) => `调整 ${login} 的套餐、额度和备注`,
    usersPacksBtn: '流量包',
    usersPacksAria: (login) => `${login} 的流量包`,
    usersDevicePacksBtn: '设备扩容',
    usersDevicePacksAria: (login) => `${login} 的年付设备扩容包`,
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
    adjustTitle: (login) => `调整 ${login}`,
    adjustPlan: '套餐',
    adjustPlanAsIs: (why) => `不改（${why}）`,
    adjustEnding: '用到什么时候',
    adjustEndingDay: '到某一天为止',
    adjustEndingNever: '长期，直到你拿掉',
    adjustUntil: '最后一天',
    adjustUntilMissing: '请选套餐的最后一天，或者改成长期。',
    adjustUntilPast: '套餐的最后一天不能在今天之前。',
    adjustLimits: '只给这个账号设的额度',
    adjustLimitsNote: '留空就是不单独设，按灰字的来（套餐或 hub.yaml 给的）。填了的，用户买了套餐也不会变。',
    adjustByPlan: '按套餐来',
    adjustInGib: (name) => `${name}（GiB）`,
    adjustInMibs: (name) => `${name}（MiB/秒）`,
    adjustWrong: {
      devices: '设备请填 1 到 1000 的整数，或者留空。',
      services: '每台设备的服务请填 1 到 64 的整数，或者留空。',
      keys: 'API 密钥请填 1 到 100 的整数，或者留空。',
      streams: '每个服务的同时连接请填 1 到 4096 的整数，或者留空。',
      quota: '每月流量请填大于 0 的数字，或者留空。不想限制，请勾选“不限”。',
      rate: '每条连接的速度最低 4 KiB/秒，也就是 0.004 MiB/秒。不想限制，请勾选“不单独限速”。',
    },
    adjustNote: '备注',
    adjustNoteNote: '只有管理员看得到，最多 200 个字。',
    toastAdjusted: (login) => `${login} 的改动已保存`,
    packsTitle: (login) => `${login} 的流量包`,
    packsNone: '现在没有流量包。',
    packLeft: (left, all) => `还剩 ${left}，一共 ${all}`,
    packUsedUp: (all) => `已经用完，一共 ${all}`,
    packUntil: (date) => `${date} 到期`,
    packFromAdmin: '管理员发的',
    packFromOrder: (id) => `订单 ${id}`,
    givePackHeading: '发一个流量包',
    givePackMore: '再发一个',
    givePackNote: '每月的额度用完之后才会用到。到期时没用完的作废。',
    givePackSize: '流量（GiB）',
    givePackDays: '有效天数',
    givePackBtn: '发放',
    givePackSizeWrong: '流量请填数字，最少 0.001 GiB，最多 1048576 GiB。',
    givePackDaysWrong: '有效天数请填 1 到 3650 的整数。',
    toastPackGiven: (login, size) => `已给 ${login} 发放 ${size} 流量包`,
    takePackBtn: '收回',
    takePackAria: (size, date) => `收回 ${size}、${date} 到期的流量包`,
    takePackTitle: (login, size) => `收回 ${login} 的 ${size} 流量包？`,
    takePackLeft: (left) => `还没用的 ${left} 马上不能再用。`,
    takePackPaid: (order) => `这是用户花钱买的（订单 ${order}）。这里只收回流量包，不会退钱，退款要到支付平台去办。`,
    takePackPoints: ['已经用掉的流量不会退回来。', '收回之后不能恢复，只能重新发一个。'],
    toastPackTaken: (login) => `已收回 ${login} 的流量包`,
    devicePacksTitle: (login) => `${login} 的设备扩容`,
    devicePacksNone: '现在没有生效中的年付设备扩容包。',
    devicePackCount: (n) => `+${n} 台设备名额`,
    giveDevicePackHeading: '发放设备扩容包',
    giveDevicePackMore: '再发一个',
    giveDevicePackNote: '叠加在基础额度或套餐的设备上限之上，按有效期（默认 365 天）生效。',
    giveDevicePackCount: '增加设备数（台）',
    giveDevicePackDays: '有效天数',
    giveDevicePackBtn: '发放',
    giveDevicePackCountWrong: '设备数请填 1 到 500 的整数。',
    giveDevicePackDaysWrong: '有效天数请填 1 到 3650 的整数。',
    toastDevicePackGiven: (login, count) => `已给 ${login} 发放 +${count} 台设备扩容`,
    takeDevicePackBtn: '收回',
    takeDevicePackAria: (count, date) => `收回 +${count} 台、${date} 到期的设备扩容包`,
    takeDevicePackTitle: (login, count) => `收回 ${login} 的 +${count} 台设备扩容包？`,
    takeDevicePackPaid: (order) => `这是用户花钱买的（订单 ${order}）。这里只收回名额，不会退钱，退款要到支付平台去办。`,
    takeDevicePackPoints: ['设备上限会立即扣减对应名额，但已登录的设备不会被自动移除。', '收回之后不能恢复，只能重新发放。'],
    toastDevicePackTaken: (login) => `已收回 ${login} 的设备扩容包`,
    ordersSub: (shown, total) => (shown === total ? `最近 ${total} 个订单。` : `筛选出 ${shown} / 最近 ${total} 个订单。`),
    ordersStatTotal: '已载入订单',
    ordersStatPaid: '已付款',
    ordersStatPending: '待付款',
    ordersStatCancelled: '已取消',
    ordersStatPaidSub: (revenue) => `实收 ${revenue}`,
    ordersColWhat: '买了什么',
    ordersColUser: '用户',
    ordersColAmount: '金额',
    ordersColState: '状态',
    ordersColTime: '下单时间',
    ordersColTrade: '支付平台的交易号',
    ordersPack: (size, days) => `${size} · ${days} 天有效`,
    ordersDevices: (count, days) => `+${count} 台设备 · ${days} 天有效`,
    ordersPaidAt: (at) => `${at} 付款`,
    ordersLoadMore: '加载最近 500 个',
    ordersEmptyTitle: '还没有订单',
    ordersEmptyBody: '有人买套餐、设备扩容或流量包之后，订单会显示在这里。',
    devicesSub: (shown, total) =>
      (shown === total ? `共 ${total} 台设备` : `显示 ${shown} / 共 ${total} 台设备`) + '（只读视图，不展示服务访问地址）。',
    devicesStatOnline: '在线设备',
    devicesStatOffline: '离线设备',
    devicesStatVacant: '待登录',
    devicesStatReady: '就绪服务',
    devicesColDevice: '设备',
    devicesColUser: '所属用户',
    devicesColState: '状态',
    devicesColSystem: '系统与版本',
    devicesColServices: '服务',
    devicesServicesCount: (total, ready) => `${total} 个，${ready} 个就绪`,
    devicesPublicCount: (open) => `${open} 个公开`,
    devicesEmptyTitle: '还没有设备',
    devicesEmptyBody: '用户登录设备后会显示在这里。',
    lookupTitle: '查查是谁的',
    lookupPlaceholder: '粘贴一个地址、设备 ID 或用户名，查它是谁的',
    lookupBtn: '查找',
    lookupNote: '这里不保存你输入的内容。查到了谁，会记进审计日志。',
    lookupNothing: '没有找到。地址要粘贴完整；换过地址，或者服务已经移除，旧地址就查不到了。',
    lookupService: '服务',
    lookupDevice: '设备',
    lookupAccount: '账号',
    lookupOn: '在设备',
    lookupOf: '属于账号',
    accountMissing: '找不到这个账号',
    accountMissingBody: (id) => `这个门户上没有 ID 为 ${id} 的账号。`,
    accountPlan: '套餐',
    accountLimits: '现在的额度',
    accountOwn: '单独为这个账号设的',
    accountDevicePacks: '年付设备扩容',
    accountTrafficPacks: '流量包',
    accountDevices: '这个账号的设备',
    accountNoDevices: '现在没有设备。',
    timelineLead: '人做过的操作保留 180 天，设备发生过的事保留 90 天，最近的在前。',
    timelineDone: '人做的',
    timelineHappened: '设备发生的',
    timelineWho: '谁或哪台设备',
    timelineSelf: '用户自己',
    export: '导出',
    exportHas: '把这个账号还保存着的情况存成一个 JSON 文件：账号和额度、登录网页的记录、订单、每个月的用量、最近 35 天每天的流量、设备和发生过的每件事，还有操作记录。记录多的账号，文件会比较大。如果浏览器说下载失败，文件就不完整，请重新导一次。',
    exportHasNot: '里面有来源 IP、邮箱和你写的备注，转给别人之前请先看一遍。没有服务的地址、密钥和登录凭证。管理员对这个账号做过的事也在里面，但不写是哪个管理员、从哪里做的。导出这件事会记进审计日志，文件里也有这一条。',
    exportBtn: '下载 JSON',
    deviceOf: '属于',
    deviceMissing: '找不到这台设备',
    deviceMissingBody: '这个门户上没有它，也没有它留下的记录。事件保留 90 天。',
    deviceRtt: '到中继的往返',
    deviceJoined: '加入账号',
    deviceCert: '证书到期',
    deviceId: '设备 ID',
    deviceNoServices: '这台设备没有服务。',
    serviceColWho: '谁能访问',
    serviceColMoved: '流量',
    statAccounts: '账号',
    statAccountsValue: (n) => `${n} 个`,
    statAccountsSub: (active, disabled) => `这个月 ${active} 个有流量` + (disabled ? `，${disabled} 个已停用` : ''),
    statDevices: '设备',
    statDevicesValue: (online) => `${online} 台在线`,
    statDevicesSub: (total, ready) => `共 ${total} 台，${ready} 个服务可以访问`,
    statTrafficMore: '看流量明细',
    statTodo: '需要处理',
    statTodoNone: '没有',
    statTodoNoneSub: '额度、套餐和设备通道都正常',
    statTodoCount: (n) => `${n} 项`,
    statTodoSub: '列在下面',
    todoRelay: '中继',
    todoQuota: '这个月的流量用完了，也没有流量包',
    todoLapsed: '套餐已经失效',
    todoSlots: (percent) => `设备通道用了 ${percent}%`,
    todoWaiting: (n) => `有 ${n} 个连接在排队`,
    todoMore: (n) => `另外还有 ${n} 项没有列出。`,
    topTitle: (period) => `${period} 用得最多的账号`,
    topNone: '这个月还没有流量。',
    topAll: '看全部用户',
    recentTitle: '最近的操作',
    recentNone: '还没有记录。',
    recentAll: '看审计日志',
    recentBy: '操作人',
    partNow: '现在的负载',
    runtimeLead: (since) => `下面的数字从门户这次启动（${since}）算起，重启之后重新计。`,
    userTabsAria: '这个账号的各页',
    userTabs: { overview: '概览', devices: '设备', events: '记录', more: '额度与资料' },
    seenTabsAria: '这台设备的各页',
    seenTabs: { overview: '概览', machine: '这台电脑', events: '记录' },
    deviceIdentity: '登记与连接',
    sortAria: '排序',
    sortUsers: { seen: '最近活跃的在前', traffic: '流量多的在前', devices: '设备多的在前', created: '新加入的在前', name: '按用户名' },
    sortDevices: { online: '在线的在前', name: '按设备名', owner: '按所属用户', seen: '最近连接的在前' },
    auditSub: (shown, total) =>
      (shown === total ? `最近 ${total} 条记录` : `筛选出 ${shown} / 最近 ${total} 条记录`) + '，保留 180 天。',
    auditColAction: '操作',
    auditColUser: '操作人',
    auditColSubject: '对象',
    auditColOrigin: '来源 IP',
    auditColTime: '时间',
    auditLoadMore: '加载最近 500 条',
    auditEmptyTitle: '还没有记录',
    auditEmptyBody: '登录、设备登记与服务变更会记录在这里。',
    auditExtraDevices: (n) => `+${n} 台设备`,
    paletteGroupNav: '管理页面',
    paletteGroupUsers: '用户账号',
    paletteGroupDevices: '全部设备',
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
      'user.limits': '单独设额度',
      'user.plan': '改用户的套餐',
      'user.note': '改用户的备注',
      'user.pack': '发放流量包',
      'user.pack.delete': '收回流量包',
      'user.device_pack': '发放设备扩容',
      'user.device_pack.delete': '收回设备扩容',
      'user.export': '导出账号',
      'admin.lookup': '查到是谁的',
      'order.create': '下单',
      'order.paid': '订单付款',
      'order.cancel': '取消订单',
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
    tabs: { overview: 'Overview', traffic: 'Traffic', users: 'Users', orders: 'Orders', devices: 'Devices', audit: 'Audit' },
    gateTitle: 'Administrator access required',
    gateBody: 'Your account does not have administrator privileges. Return to your personal console to manage your devices and services.',
    kpiActiveStreams: 'Active streams',
    kpiActiveStreamsSub: (waiting) => `${waiting} queued`,
    kpiSlotCapacity: 'Slot capacity',
    kpiSlotSub: (percent) => `${percent}% utilized`,
    kpiSlotAria: 'Relay slot utilization',
    partTraffic: 'Traffic & Queue',
    partStability: 'Connectivity & Stability',
    factTotalStreams: 'Total streams',
    factToDevices: 'Sent to devices',
    factFromDevices: 'From devices',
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
    factTlsResumedRate: (n, percent) => `${n} resumed (${percent}%)`,
    searchUsersPlaceholder: 'Filter by login, name, note, or ID…',
    searchOrdersPlaceholder: 'Filter by login, item, order number, or trade number…',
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
    filterCatOrder: 'Orders',
    noMatchingRows: 'No entries match the current filter.',
    usersSub: (shown, total) => (shown === total ? `${total} account(s).` : `Showing ${shown} of ${total} account(s).`),
    usersColUser: 'User',
    usersColPlan: 'Plan & Limits',
    usersColResources: 'Devices & Services',
    usersColTraffic: (period) => `${period} traffic`,
    usersColActivity: 'Last active',
    usersColActions: 'Actions',
    usersDisabledTag: 'Disabled',
    usersResources: (devices, services) => `${devices} devices, ${services} services`,
    usersKeysCount: (keys) => `${keys} keys`,
    usersQuotaExhausted: 'Quota reached',
    usersQuotaLimit: (q) => `Quota ${q}`,
    usersQuotaNone: 'No quota',
    usersOnPacks: (q) => `Quota ${q} used up, now on packs`,
    usersSpare: (left) => `${left} left in packs`,
    usersNoPlan: 'No plan',
    usersPlanUntil: (date) => `Until ${date}`,
    usersPlanForGood: 'No end date',
    usersLapsed: (id, name) => (name ? `${name} has ended` : `No plan “${id}” in hub.yaml`),
    usersOwn: 'Own limits',
    usersExtraDevices: (n) => `+${n} extra slots`,
    usersNote: (note) => `Note: ${note}`,
    usersAdjustBtn: 'Adjust',
    usersAdjustAria: (login) => `Adjust the plan, limits and note of ${login}`,
    usersPacksBtn: 'Packs',
    usersPacksAria: (login) => `Traffic packs of ${login}`,
    usersDevicePacksBtn: 'Device slots',
    usersDevicePacksAria: (login) => `Annual device slot packs of ${login}`,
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
    adjustTitle: (login) => `Adjust ${login}`,
    adjustPlan: 'Plan',
    adjustPlanAsIs: (why) => `Leave as it is (${why})`,
    adjustEnding: 'How long',
    adjustEndingDay: 'Until a day',
    adjustEndingNever: 'Until you take it away',
    adjustUntil: 'Last day',
    adjustUntilMissing: 'Choose the last day of the plan, or let it run until you take it away.',
    adjustUntilPast: 'The last day of the plan cannot be before today.',
    adjustLimits: 'Limits for this account alone',
    adjustLimitsNote:
      'Leave a field empty to set nothing: the account then has the value in grey, which its plan or hub.yaml gives. Buying a plan does not change what you fill in here.',
    adjustByPlan: 'As the plan says',
    adjustInGib: (name) => `${name} (GiB)`,
    adjustInMibs: (name) => `${name} (MiB/s)`,
    adjustWrong: {
      devices: 'Devices takes a whole number from 1 to 1000, or nothing.',
      services: 'Services per device takes a whole number from 1 to 64, or nothing.',
      keys: 'API keys takes a whole number from 1 to 100, or nothing.',
      streams: 'Connections per service takes a whole number from 1 to 4096, or nothing.',
      quota: 'Traffic per month takes a number above 0, or nothing. For no limit, tick “Unlimited”.',
      rate: 'The lowest speed is 4 KiB/s, which is 0.004 MiB/s. For no limit, tick “No separate limit”.',
    },
    adjustNote: 'Note',
    adjustNoteNote: 'Only administrators see it. 200 characters at most.',
    toastAdjusted: (login) => `Saved the changes to ${login}`,
    packsTitle: (login) => `Traffic packs of ${login}`,
    packsNone: 'No traffic packs at the moment.',
    packLeft: (left, all) => `${left} left of ${all}`,
    packUsedUp: (all) => `Used up, ${all} in total`,
    packUntil: (date) => `Expires ${date}`,
    packFromAdmin: 'Given by an administrator',
    packFromOrder: (id) => `Order ${id}`,
    givePackHeading: 'Give a traffic pack',
    givePackMore: 'Give another',
    givePackNote: 'It is used once the traffic for the month runs out. What is left when it expires is gone.',
    givePackSize: 'Traffic (GiB)',
    givePackDays: 'Valid for how many days',
    givePackBtn: 'Give',
    givePackSizeWrong: 'Traffic takes a number from 0.001 to 1048576 GiB.',
    givePackDaysWrong: 'Days takes a whole number from 1 to 3650.',
    toastPackGiven: (login, size) => `Gave ${login} a traffic pack of ${size}`,
    takePackBtn: 'Take back',
    takePackAria: (size, date) => `Take back the traffic pack of ${size} that expires ${date}`,
    takePackTitle: (login, size) => `Take back the ${size} traffic pack of ${login}?`,
    takePackLeft: (left) => `The ${left} not used yet can no longer be used.`,
    takePackPaid: (order) => `The user paid for it (order ${order}). This only takes the pack back. It refunds no money: that is done with the payment gateway.`,
    takePackPoints: ['Traffic already used is not given back.', 'This cannot be undone. You can only give a new pack.'],
    toastPackTaken: (login) => `Took back a traffic pack of ${login}`,
    devicePacksTitle: (login) => `Device slot packs of ${login}`,
    devicePacksNone: 'No active annual device slot packs.',
    devicePackCount: (n) => `+${n} device slots`,
    giveDevicePackHeading: 'Give a device slot pack',
    giveDevicePackMore: 'Give another',
    giveDevicePackNote: 'Stacks on top of the base or plan device limit for the validity period (default 365 days).',
    giveDevicePackCount: 'Extra devices',
    giveDevicePackDays: 'Valid for how many days',
    giveDevicePackBtn: 'Give',
    giveDevicePackCountWrong: 'Extra devices takes a whole number from 1 to 500.',
    giveDevicePackDaysWrong: 'Days takes a whole number from 1 to 3650.',
    toastDevicePackGiven: (login, count) => `Gave ${login} +${count} extra device slots`,
    takeDevicePackBtn: 'Take back',
    takeDevicePackAria: (count, date) => `Take back the +${count} device slot pack expiring ${date}`,
    takeDevicePackTitle: (login, count) => `Take back +${count} device slots from ${login}?`,
    takeDevicePackPaid: (order) => `The user paid for it (order ${order}). This only removes the slots and does not refund payment.`,
    takeDevicePackPoints: ['The device cap decreases immediately, though existing enrolled devices stay online.', 'This cannot be undone. You can only grant a new pack.'],
    toastDevicePackTaken: (login) => `Removed a device slot pack from ${login}`,
    ordersSub: (shown, total) => (shown === total ? `Latest ${total} order(s).` : `Showing ${shown} of ${total} order(s).`),
    ordersStatTotal: 'Loaded orders',
    ordersStatPaid: 'Paid',
    ordersStatPending: 'Pending',
    ordersStatCancelled: 'Cancelled',
    ordersStatPaidSub: (revenue) => `Total ${revenue}`,
    ordersColWhat: 'Item',
    ordersColUser: 'User',
    ordersColAmount: 'Amount',
    ordersColState: 'Status',
    ordersColTime: 'Ordered',
    ordersColTrade: 'Gateway trade number',
    ordersPack: (size, days) => `${size} · ${days} ${days === 1 ? 'day' : 'days'}`,
    ordersDevices: (count, days) => `+${count} slots · ${days} ${days === 1 ? 'day' : 'days'}`,
    ordersPaidAt: (at) => `Paid ${at}`,
    ordersLoadMore: 'Load latest 500 orders',
    ordersEmptyTitle: 'No orders yet',
    ordersEmptyBody: 'Orders appear here once somebody buys a plan, device slots, or a traffic pack.',
    devicesSub: (shown, total) =>
      (shown === total ? `${total} device(s)` : `Showing ${shown} of ${total} device(s)`) +
      ' (read-only; service URLs are hidden from admins).',
    devicesStatOnline: 'Online',
    devicesStatOffline: 'Offline',
    devicesStatVacant: 'Vacant',
    devicesStatReady: 'Ready services',
    devicesColDevice: 'Device',
    devicesColUser: 'Owner',
    devicesColState: 'Status',
    devicesColSystem: 'Platform',
    devicesColServices: 'Services',
    devicesServicesCount: (total, ready) => `${total} total, ${ready} ready`,
    devicesPublicCount: (open) => `${open} public`,
    devicesEmptyTitle: 'No devices yet',
    devicesEmptyBody: 'Devices will appear here after users sign them in.',
    lookupTitle: 'Whose is it?',
    lookupPlaceholder: 'Paste an address, a device ID or a username',
    lookupBtn: 'Look up',
    lookupNote: 'What you type here is not saved. Whom you found goes into the audit log.',
    lookupNothing: 'Nothing found. Paste the whole address. An address that was replaced, or whose service was removed, can no longer be found.',
    lookupService: 'Service',
    lookupDevice: 'Device',
    lookupAccount: 'Account',
    lookupOn: 'on device',
    lookupOf: 'belongs to account',
    accountMissing: 'Account not found',
    accountMissingBody: (id) => `There is no account with the ID ${id} on this hub.`,
    accountPlan: 'Plan',
    accountLimits: 'Limits now',
    accountOwn: 'Set for this account alone',
    accountDevicePacks: 'Annual device slot packs',
    accountTrafficPacks: 'Traffic packs',
    accountDevices: 'Devices of this account',
    accountNoDevices: 'No devices now.',
    timelineLead: 'What people did is kept for 180 days, what happened to devices for 90. The latest comes first.',
    timelineDone: 'Done by people',
    timelineHappened: 'Happened to devices',
    timelineWho: 'Who or which device',
    timelineSelf: 'The user',
    export: 'Export',
    exportHas: 'Saves what the hub still keeps of this account as a JSON file: the account and its limits, sign-ins on the web, orders, usage for each month, traffic for each of the last 35 days, devices and everything that happened to them, and audit records. The file can be large when there is a lot on record. If the browser says the download failed, the file is not complete: export it again.',
    exportHasNot: 'It has source IPs, an email address and your note in it, so read it before you pass it on. It has no service addresses, keys or sessions. What administrators did to this account is in it, but not which of them it was or from where. The export itself goes into the audit log, and into the file as well.',
    exportBtn: 'Download JSON',
    deviceOf: 'Belongs to',
    deviceMissing: 'Device not found',
    deviceMissingBody: 'This hub has no such device and no records of it. Events are kept for 90 days.',
    deviceRtt: 'Relay RTT',
    deviceJoined: 'Joined the account',
    deviceCert: 'Certificate expiry',
    deviceId: 'Device ID',
    deviceNoServices: 'This device has no services.',
    serviceColWho: 'Who can access',
    serviceColMoved: 'Traffic',
    statAccounts: 'Accounts',
    statAccountsValue: (n) => n,
    statAccountsSub: (active, disabled) => `${active} moved traffic this month` + (disabled ? `, ${disabled} disabled` : ''),
    statDevices: 'Devices',
    statDevicesValue: (online) => `${online} online`,
    statDevicesSub: (total, ready) => `${total} in all, ${ready} services reachable`,
    statTrafficMore: 'Traffic in detail',
    statTodo: 'Needs attention',
    statTodoNone: 'Nothing',
    statTodoNoneSub: 'Quotas, plans and device channels are fine',
    statTodoCount: (n) => (n === '1' ? '1 item' : `${n} items`),
    statTodoSub: 'Listed below',
    todoRelay: 'Relay',
    todoQuota: 'Month used up, no traffic pack left',
    todoLapsed: 'Plan no longer applies',
    todoSlots: (percent) => `${percent}% of device channels in use`,
    todoWaiting: (n) => (n === 1 ? '1 connection is waiting' : `${n} connections are waiting`),
    todoMore: (n) => `${n} more not listed.`,
    topTitle: (period) => `Heaviest accounts in ${period}`,
    topNone: 'No traffic yet this month.',
    topAll: 'All users',
    recentTitle: 'Latest operations',
    recentNone: 'Nothing recorded yet.',
    recentAll: 'Audit log',
    recentBy: 'By',
    partNow: 'Load right now',
    runtimeLead: (since) => `The numbers below count from this start of the hub (${since}) and begin again after a restart.`,
    userTabsAria: 'Pages of this account',
    userTabs: { overview: 'Overview', devices: 'Devices', events: 'History', more: 'Limits & details' },
    seenTabsAria: 'Pages of this device',
    seenTabs: { overview: 'Overview', machine: 'This computer', events: 'History' },
    deviceIdentity: 'Enrolment and connection',
    sortAria: 'Sort by',
    sortUsers: { seen: 'Latest activity first', traffic: 'Most traffic first', devices: 'Most devices first', created: 'Newest first', name: 'By login' },
    sortDevices: { online: 'Online first', name: 'By device name', owner: 'By owner', seen: 'Latest connection first' },
    auditSub: (shown, total) =>
      (shown === total ? `Latest ${total} entries` : `Showing ${shown} of ${total} entries`) + '. Retained for 180 days.',
    auditColAction: 'Action',
    auditColUser: 'Actor',
    auditColSubject: 'Subject',
    auditColOrigin: 'Source IP',
    auditColTime: 'Time',
    auditLoadMore: 'Load latest 500 entries',
    auditEmptyTitle: 'No audit entries yet',
    auditEmptyBody: 'Sign-ins, enrollments, and service changes are recorded here.',
    auditExtraDevices: (n) => `+${n} devices`,
    paletteGroupNav: 'Admin pages',
    paletteGroupUsers: 'Accounts',
    paletteGroupDevices: 'Devices',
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
      'user.limits': 'User limits set',
      'user.plan': 'User plan changed',
      'user.note': 'User note changed',
      'user.pack': 'Traffic pack given',
      'user.pack.delete': 'Traffic pack taken back',
      'user.device_pack': 'Device slots given',
      'user.device_pack.delete': 'Device slots taken back',
      'user.export': 'Account exported',
      'admin.lookup': 'Looked up the owner',
      'order.create': 'Order placed',
      'order.paid': 'Order paid',
      'order.cancel': 'Order cancelled',
      'login.denied': 'Web login denied',
      login: 'Web sign-in',
      logout: 'Web sign-out',
    },
  },
}
