// Personal console (/app) i18n strings. Loaded exclusively by /app.
import type { Limit } from '@/lib/billing'
import type { Locale } from '@/lib/locale'

export interface AccountMessages {
  tabDevices: string
  tabTraffic: string
  tabKeys: string
  tabBilling: string
  adminPortalLink: string
  titles: { list: string; traffic: string; device: string; service: string; keys: string; billing: string; me: string }
  backToDevices: string
  missingTitle: (what: string) => string
  missingBody: string
  missingBtn: string
  missingDeviceWord: string
  missingServiceWord: string
  usageDevices: string
  usageServices: string
  usageServicesMax: (max: string) => string
  usageTraffic: (period: string) => string
  usageQuotaAria: string
  usageQuotaHint: string
  usageUnlimitedHint: string
  usageSpare: (left: string) => string
  usageMore: string
  quotaExhaustedTitle: string
  quotaExhaustedBody: string
  quotaBuyHint: string
  quotaOnPacksTitle: string
  quotaOnPacksBody: (left: string) => string
  svcColName: string
  svcColState: string
  svcColWho: string
  svcColAddress: string
  svcColTraffic: string
  svcStreamsCount: (n: string) => string
  svcDirectCount: (n: string) => string
  noPublicAddress: string
  copyAddress: string
  copyAddressAria: (name: string) => string
  copySecretToast: string
  noServicesYet: string
  addServiceSummary: string
  addServiceIntro: (deviceName: string) => string
  addServiceFooterBefore: string
  addServiceFooterAfter: string
  addServiceScenariosLink: string
  manageDeviceAria: (name: string) => string
  addAnotherDevice: string
  addFirstDeviceTitle: string
  addFirstDeviceLead: string
  stepInstallTitle: string
  stepInstallBody: string
  stepInstallWinBefore: string
  stepInstallWinOr: string
  stepInstallWinAfter: string
  stepLoginTitle: string
  stepLoginBody: string
  stepLoginRelay: (relay: string) => string
  stepExposeTitle: string
  stepExposeBody: string
  stepExposeCombinedBefore: string
  stepExposeCombinedAfter: string
  vacantBannerTitle: string
  vacantBannerBody: string
  factState: string
  factSystem: string
  factVersion: string
  factRtt: string
  factJoined: string
  factCertExpiry: string
  factDeviceId: string
  meLead: string
  meElsewhere: string
  sectionServices: string
  sectionDisableDevice: string
  revokeKeyTitle: string
  revokeKeyDesc: string
  revokeKeyBtn: string
  removeDeviceTitle: string
  removeDeviceDesc: string
  removeDeviceBtn: string
  sectionHowToAccess: string
  sectionWhoCanAccess: string
  sectionRuntime: string
  sectionDelete: string
  connectPrimaryHeading: string
  connectSecondaryHeading: string
  connectDesc: string
  connectHttpPrivateDesc: string
  connectSshHint: string
  connectSshGenericSummary: string
  connectSshUserPlaceholder: string
  connectSshConfigSummary: string
  connectOrcaHint: string
  connectHttpPrivateHint: string
  addressAriaVisible: string
  addressAriaHidden: string
  addressCopied: string
  addressSecretDesc: string
  addressLoginDesc: string
  addressPublicDesc: string
  addressSecretTlsNote: string
  addressHttpTlsNote: string
  rotateAddressBtn: string
  noWebDomainSuffix: string
  currentModeTag: string
  tightenToThis: string
  tightenAria: (name: string) => string
  tcpOnlyPrivateNote: string
  widenOnDeviceNote: (deviceName: string) => string
  widenAfterTightenNote: string
  allowedDevicesHeading: (reachText: string) => string
  allowedDevicesDesc: string
  tightenAllowlistBtn: string
  allowMoreHint: (deviceName: string) => string
  factProto: string
  factActiveStreams: string
  factActiveStreamsMore: (waiting: string, max: string) => string
  factIdleStreams: string
  factIdleUnverified: (n: string) => string
  factIdlePrewarmed: string
  factDirect: string
  factTotalStreams: string
  factTrafficUp: string
  factTrafficDown: string
  factLastProbe: string
  probeOk: string
  probeFail: string
  probeNever: string
  probeLatency: (at: string, latency: string) => string
  probeErrorAt: (at: string, err: string) => string
  factLastError: string
  noRecord: string
  factAddedAt: string
  factServiceId: string
  probeExplain: string
  probeBusy: string
  probeBtn: string
  deleteServiceTitle: string
  deleteServiceDesc: string
  deleteServiceBtn: string
  resumeServiceBtn: string
  dlgRenameDeviceTitle: string
  dlgNameLabel: string
  dlgRenameDeviceNote: string
  toastRenamed: string
  dlgRevokeDeviceTitle: (name: string) => string
  dlgRevokeDevicePoints: [string, string, [string, string], string]
  toastDeviceRevoked: string
  dlgRemoveDeviceTitle: (name: string) => string
  dlgRemoveDevicePoints: (count: number, names: string) => [string, string, string]
  toastDeviceRemoved: string
  dlgRenameServiceTitle: string
  dlgRenameServiceNote: string
  dlgPauseServiceTitle: (name: string) => string
  dlgPauseServicePoints: [string, string]
  dlgPauseServiceYes: string
  toastServicePaused: string
  toastServiceResumed: string
  toastResumeFailed: (msg: string) => string
  dlgRemoveServiceTitle: (name: string) => string
  dlgRemoveServicePoints: (hasAddr: boolean) => [string, string, string]
  toastServiceRemoved: string
  dlgReaddressTitle: (name: string) => string
  dlgReaddressPoints: [string, string, string]
  toastReaddressed: string
  dlgNarrowTitle: (name: string, modeName: string) => string
  dlgNarrowPoints: (toPrivate: boolean) => [string, string, string]
  dlgNarrowYes: string
  toastNarrowed: string
  dlgLimitTitle: string
  dlgLimitLead: (currentlyAll: boolean) => string
  dlgLimitLegend: string
  dlgLimitEmpty: string
  toastAllowlistUpdated: string
  toastProbeOk: (latency: string) => string
  toastProbeFail: (err: string) => string
  toastProbeError: (msg: string) => string
  keysSubBefore: string
  keysSubLink: string
  keysSubAfter: string
  keysCreateBtn: string
  keysLimitReached: (count: number) => string
  keysColName: string
  keysColScopes: string
  keysColExpiry: string
  keysColLastUsed: string
  keysColActions: string
  keysNeverExpires: string
  keysExpired: string
  keysExpiresIn: (left: string) => string
  keysUsedTimes: (n: string) => string
  keysNeverUsed: string
  keysRevokeAria: (name: string) => string
  keysCountSummary: (count: number, max: number) => string
  keysEmptyTitle: string
  keysEmptyBody: string
  dlgCreateKeyTitle: string
  dlgCreateKeyNameNote: string
  dlgCreateKeyScopesLegend: string
  dlgCreateKeyScopesNote: string
  dlgCreateKeyTtlLabel: string
  dlgCreateKeyTtlNote: string
  dlgCreateKeyYes: string
  dlgCreateKeyNoScopesErr: string
  ttlOptions: [seconds: number, text: string][]
  secretCreatedTitle: string
  secretSaveWarningTitle: string
  secretSaveWarningBody: string
  secretCopyLabel: string
  secretEnrollHintBefore: string
  secretEnrollHintAfter: string
  secretApiHintBefore: string
  secretApiHintCode: string
  secretApiHintAfter: string
  secretDoneBtn: string
  dlgDropKeyTitle: (name: string) => string
  dlgDropKeyPoints: [string, string, string]
  toastKeyRevoked: string
  haveHeading: string
  haveNoPlan: string
  haveNoPlanBody: string
  haveUntil: (date: string, left: string) => string
  haveForGood: string
  haveAlone: (names: string) => string
  havePack: (left: string) => string
  havePackBody: (all: string, date: string) => string
  limitUsed: (used: string, max: string) => string
  buyHeading: string
  buyIntro: string
  buyNothing: string
  offerHeading: string
  offerClosed: string
  offerClosedEmpty: string
  planPerMonth: string
  planFreeName: string
  planFreeNote: string
  planFreePrice: string
  planFreeSub: string
  planFreeBadge: string
  planFreeCurrent: string
  planSpec: Record<Limit, string>
  planInstead: (value: string) => string
  planRest: string
  planYours: string
  planYoursForGood: string
  planBuyBtn: string
  planRenewBtn: string
  planSwitchBtn: string
  buyAria: (what: string, name: string) => string
  packsHeading: string
  packsIntro: string
  packQuotaLabel: string
  packBody: (size: string, days: number) => string
  packUseless: string
  dlgBuyTitle: (name: string) => string
  dlgRenewTitle: (name: string) => string
  dlgSwitchTitle: (name: string) => string
  dlgBuyMonths: string
  months: (n: number) => string
  dlgBuyChannel: string
  dlgBuyTotal: string
  dlgBuyYes: string
  dlgBuyGateway: string
  ruleNew: string
  ruleRenew: (name: string, date: string) => string
  ruleSwitch: (from: string, to: string) => string
  ruleGone: (from: string, to: string) => string
  ruleAlone: (names: string) => string
  rulePack: (days: number) => [string, string]
  payOpeningTitle: string
  payOpeningBody: string
  payOpeningBtn: string
  payBadAddress: string
  backWaitingTitle: string
  backWaitingBody: string
  backPaidTitle: string
  backPaidPlan: (title: string) => string
  backPaidPack: (title: string) => string
  backLateTitle: string
  backLateBody: string
  backLateBtn: string
  backLostTitle: string
  backLostBody: string
  ordersHeading: string
  ordersNone: string
  ordersColWhat: string
  ordersColAmount: string
  ordersColState: string
  ordersColTime: string
  ordersPaidAt: (at: string) => string
  ordersPendingNote: string
  // The list of devices: what there is at a glance, what needs a look, and what can be done from the row.
  svcColActions: string
  svcDeleteShort: string
  svcResumeShort: string
  svcPauseAria: (name: string) => string
  svcResumeAria: (name: string) => string
  svcDeleteAria: (name: string) => string
  copyConnect: string
  copyConnectAria: (name: string) => string
  copyConnectToast: string
  homeAddDevice: string
  homeAddDeviceClose: string
  statOnline: (n: string) => string
  statDevicesSub: (all: string, max: string) => string
  statReady: (n: string) => string
  statServicesSub: (all: string) => string
  statAttention: string
  statAttentionNone: string
  statAttentionNoneSub: string
  statAttentionCount: (n: string) => string
  statAttentionSub: string
  attentionTitle: string
  attentionMore: (n: string) => string
  homeSearch: string
  homeFilterAria: string
  homeFilterAll: string
  homeFilterOnline: string
  homeFilterTrouble: string
  homeNoMatch: string
  homeClear: string
  devTabsAria: string
  devTabs: { overview: string; machine: string; events: string; settings: string }
  settingsRenameTitle: string
  settingsRenameDesc: string
  sectionIdentity: string
  // Upgraded dashboard, service flow, keys, profile, and complete 3-category billing shop
  viewByDevice: string
  viewAllServices: string
  homeFilterOffline: string
  svcProbeShort: string
  svcProbeAria: (name: string) => string
  collapseDeviceAria: (name: string) => string
  expandDeviceAria: (name: string) => string
  svcFlowClient: string
  svcFlowRelay: string
  svcFlowDevice: string
  svcFlowDirect: (n: string) => string
  keysStatTotal: string
  keysStatActive: string
  keysStatExpiring: string
  keysStatUnused: string
  meRoleMember: string
  meRoleAdmin: string
  meEndpointsHeading: string
  meHubUrl: string
  meRelayAddr: string
  meTunnelDomain: string
  shopTabPlans: string
  shopTabPlansSub: string
  shopTabDevices: string
  shopTabDevicesSub: string
  shopTabPacks: string
  shopTabPacksSub: string
  shopMonthlyBadge: string
  shopYearlyBadge: string
  shopAnnualValidBadge: (days: number) => string
  haveExtraDevices: (n: string) => string
  haveDevicePack: (n: string) => string
  haveDevicePackBody: (date: string, left: string) => string
  devOffersHeading: string
  devOffersIntro: string
  devPerYear: string
  devSlotsUnit: (n: string) => string
  dlgBuyYears: string
  years: (n: number) => string
  dlgBuyQty: string
  qtyUnit: (n: number) => string
  ruleDevicePack: (slots: string, days: number) => [string, string]
  backPaidDevices: (title: string) => string
  ordersColActions: string
  orderResumePayBtn: string
  orderCancelBtn: string
  dlgResumePayTitle: (title: string) => string
  dlgResumePayYes: string
  dlgCancelOrderTitle: (title: string) => string
  dlgCancelOrderPoints: [string, string]
  dlgCancelOrderYes: string
  toastOrderCancelled: string
  paletteDevices: string
  paletteServices: string
}

export const ACCOUNT_MESSAGES: Record<Locale, AccountMessages> = {
  zh: {
    tabDevices: '设备与服务',
    tabTraffic: '流量',
    tabKeys: 'API 密钥',
    tabBilling: '套餐与用量',
    adminPortalLink: '管理后台',
    titles: {
      list: '设备与服务',
      traffic: '流量',
      device: '设备',
      service: '服务',
      keys: 'API 密钥',
      billing: '套餐与用量',
      me: '你的账号',
    },
    backToDevices: '设备与服务',
    missingTitle: (what) => '找不到' + what,
    missingBody: '它可能已被移除，或者不属于你的账号。',
    missingBtn: '返回设备与服务',
    missingDeviceWord: '这台设备',
    missingServiceWord: '这个服务',
    usageDevices: '设备',
    usageServices: '服务',
    usageServicesMax: (max) => `每台设备最多 ${max} 个`,
    usageTraffic: (period) => `${period} 流量`,
    usageQuotaAria: '本月流量用量',
    usageQuotaHint: '收发合计，每月按 UTC 重新计算',
    usageUnlimitedHint: '收发合计，没有额度限制',
    usageSpare: (left) => `另有流量包，还剩 ${left}`,
    usageMore: '查看套餐与用量',
    quotaExhaustedTitle: '本月的流量额度已经用完',
    quotaExhaustedBody: '全部服务停止转发，下个月（按 UTC 计算）自动恢复。设备的登录不受影响。',
    quotaBuyHint: '买流量包，或者买流量更多的套餐，付款确认后马上恢复。',
    quotaOnPacksTitle: '本月的流量额度已经用完，正在用流量包',
    quotaOnPacksBody: (left) => `流量包还剩 ${left}，服务照常能用。流量包也用完之后，全部服务停止转发，下个月（按 UTC 计算）自动恢复。`,
    svcColName: '服务',
    svcColState: '状态',
    svcColWho: '谁能访问',
    svcColAddress: '地址',
    svcColTraffic: '流量',
    svcStreamsCount: (n) => `${n} 次连接`,
    svcDirectCount: (n) => `，${n} 台直连`,
    noPublicAddress: '没有对外地址',
    copyAddress: '复制地址',
    copyAddressAria: (name) => `复制 ${name} 的地址`,
    copySecretToast: '地址已复制。它等同于密码，请只交给信任的人',
    noServicesYet: '还没有服务。',
    addServiceSummary: '添加服务',
    addServiceIntro: (deviceName) =>
      `添加服务只能在“${deviceName}”上操作，控制台不能替它打开入口。在那台设备的终端里运行，例如：`,
    addServiceFooterBefore: '分别接出 Orca、SSH、3000 端口网页、5432 端口 TCP。运行 ',
    addServiceFooterAfter: ' 列出全部模板。',
    addServiceScenariosLink: '查看完整场景指南 →',
    manageDeviceAria: (name) => '管理设备 ' + name,
    addAnotherDevice: '添加另一台设备',
    addFirstDeviceTitle: '添加第一台设备',
    addFirstDeviceLead: '完成下面三步，设备和服务会自动出现在这里。',
    stepInstallTitle: '安装 whale',
    stepInstallBody: '在提供服务的那台设备上打开终端（macOS 或 Linux），不需要管理员权限。',
    stepInstallWinBefore: 'Windows 请下载 ',
    stepInstallWinOr: ' 或 ',
    stepInstallWinAfter: ' 程序。',
    stepLoginTitle: '登录这台设备',
    stepLoginBody: '新开一个终端运行，在浏览器里核对验证码并批准。',
    stepLoginRelay: (relay) => `设备需要能向外连接 ${relay}（TCP）。`,
    stepExposeTitle: '接出一个服务',
    stepExposeBody: '选一条符合你场景的命令，或者替换为你的端口：',
    stepExposeCombinedBefore: '也可以把第 2、3 步合成一条，例如 ',
    stepExposeCombinedAfter: ' 或 ',
    vacantBannerTitle: '这个位置现在没有机器登录',
    vacantBannerBody: '服务和地址都留着。在原来的机器上重新登录，或者在另一台机器上用同样的名字登录并批准接替。',
    factState: '状态',
    factSystem: '系统',
    factVersion: 'whale 版本',
    factRtt: '到中继的往返',
    factJoined: '加入账号',
    factCertExpiry: '证书到期',
    factDeviceId: '设备 ID',
    meLead: '门户记着你第一次和最近一次用 GitHub 登录网页的时间、来源 IP 和浏览器，以及你的 GitHub 主页上谁都看得到的几项。你和门户的管理员看得到，别的账号看不到。',
    meElsewhere: '每台电脑的情况和发生过的事，在那台设备自己的页面上。',
    sectionServices: '服务',
    sectionDisableDevice: '停用这台设备',
    revokeKeyTitle: '吊销密钥',
    revokeKeyDesc: '设备立即断开。位置、服务和地址保留，重新登录后恢复。设备丢失时先做这一步。',
    revokeKeyBtn: '吊销密钥',
    removeDeviceTitle: '移除设备',
    removeDeviceDesc: '连同它的全部服务和地址一起删除，无法撤销。',
    removeDeviceBtn: '移除设备',
    sectionHowToAccess: '怎么访问',
    sectionWhoCanAccess: '谁能访问',
    sectionRuntime: '运行情况',
    sectionDelete: '删除',
    connectPrimaryHeading: '从你的另一台设备连接',
    connectSecondaryHeading: '也可以从你的另一台设备连接',
    connectDesc: '在登录了同一账号的设备上运行，本机会开出一个回环端口。用 --listen 127.0.0.1:端口 可指定固定端口。',
    connectHttpPrivateDesc: '在登录了同一账号的设备上运行，将服务映射到本地回环端口 18080。',
    connectSshHint: '直接通过 SSH ProxyCommand 登录（把“用户名”换成你的）：',
    connectSshGenericSummary: '如果这个 TCP 服务是 SSH，查看 ProxyCommand 与 ~/.ssh/config 用法',
    connectSshUserPlaceholder: '用户名',
    connectSshConfigSummary: '写入 ~/.ssh/config 长期使用（支持 ssh / scp / rsync / 远程 IDE）',
    connectOrcaHint: 'Orca 快捷配对：在提供服务的电脑上运行下面命令生成配对链接或手机二维码：',
    connectHttpPrivateHint: '本地端口打开后，可在浏览器或 curl 访问 http://127.0.0.1:18080。',
    addressAriaVisible: '地址',
    addressAriaHidden: '地址，密钥部分已隐藏',
    addressCopied: '地址已复制',
    addressSecretDesc: '地址等同于密码：拿到它的人就能连上这个服务。请只交给信任的人，填进支持 WebSocket 的应用里。',
    addressLoginDesc: '只有你自己能打开：在任何浏览器里打开它，用你的 GitHub 账号登录。别人用自己的账号登录会被拒绝。',
    addressPublicDesc: '任何人都能打开。这个服务自己必须有可靠的登录或鉴权。',
    addressSecretTlsNote: 'TLS 在中继处解开，应用需要自己验证连接者，敏感内容应由应用自己加密。',
    addressHttpTlsNote: 'HTTPS 到中继为止，中继会处理明文的网页请求，和普通反向代理一样。',
    rotateAddressBtn: '更换地址',
    noWebDomainSuffix: '。当前门户暂未启用网页域名，不能使用',
    currentModeTag: '现在的方式',
    tightenToThis: '收紧为此',
    tightenAria: (name) => '收紧为' + name,
    tcpOnlyPrivateNote: 'TCP 服务目前只有私有这一种方式。',
    widenOnDeviceNote: (deviceName) =>
      `放宽访问范围只能在“${deviceName}”上运行上面的命令，控制台和 API 密钥只能收紧。`,
    widenAfterTightenNote: '收紧之后，只有在提供它的设备上才能再放宽。',
    allowedDevicesHeading: (reachText) => `可以连接的设备：${reachText}`,
    allowedDevicesDesc: '这份名单管的是用 whale connect 连接的设备。',
    tightenAllowlistBtn: '收紧名单',
    allowMoreHint: (deviceName) => `要允许更多设备，在“${deviceName}”上运行，all 也可以换成逗号分隔的设备名：`,
    factProto: '协议',
    factActiveStreams: '进行中的连接',
    factActiveStreamsMore: (waiting, max) => `排队 ${waiting}，最多同时 ${max}`,
    factIdleStreams: '空闲连接',
    factIdleUnverified: (n) => `另有 ${n} 条待确认`,
    factIdlePrewarmed: '预先建立，等待访问者',
    factDirect: '正在直连',
    factTotalStreams: '累计连接',
    factTrafficUp: '发往设备',
    factTrafficDown: '来自设备',
    factLastProbe: '最近一次检查',
    probeOk: '通过',
    probeFail: '没有通过',
    probeNever: '还没有检查过',
    probeLatency: (at, latency) => `${at}，用时 ${latency}`,
    probeErrorAt: (at, err) => (err ? `${at}，${err}` : at),
    factLastError: '最近一次异常',
    noRecord: '没有记录',
    factAddedAt: '添加于',
    factServiceId: '服务 ID',
    probeExplain: '端到端检查：中继经由设备真实连接一次目标程序，不发送任何业务数据。',
    probeBusy: '正在检查…',
    probeBtn: '检查一次',
    deleteServiceTitle: '删除服务',
    deleteServiceDesc: '地址永久失效，无法撤销。只想临时停用，请用“暂停”。',
    deleteServiceBtn: '删除服务',
    resumeServiceBtn: '恢复服务',
    dlgRenameDeviceTitle: '给设备改名',
    dlgNameLabel: '名字',
    dlgRenameDeviceNote: '命令里用它指代这台设备，例如 whale connect 设备名/服务名。改名后，已经写在脚本里的旧名字会失效。',
    toastRenamed: '名字已修改',
    dlgRevokeDeviceTitle: (name) => `吊销“${name}”的密钥？`,
    dlgRevokeDevicePoints: [
      '这台设备立即断开，它手里的密钥不能再用。',
      '设备的位置、它的服务和地址都保留。',
      ['要恢复，在那台机器上重新运行 ', ' 并批准。'],
      '别的机器用同样的名字登录时，经你批准也可以接替这个位置。',
    ],
    toastDeviceRevoked: '密钥已吊销，设备已断开',
    dlgRemoveDeviceTitle: (name) => `移除“${name}”？`,
    dlgRemoveDevicePoints: (count, names) => [
      '设备立即断开，不再属于你的账号。',
      count ? `它的 ${count} 个服务（${names}）一起删除，地址永久失效。` : '它没有服务。',
      '无法撤销。那台机器上的 whale 程序不会被卸载。',
    ],
    toastDeviceRemoved: '设备已移除',
    dlgRenameServiceTitle: '给服务改名',
    dlgRenameServiceNote: '小写字母开头，只用小写字母、数字和连字符。对外的地址不变，whale connect 命令要用新名字。',
    dlgPauseServiceTitle: (name) => `暂停“${name}”？`,
    dlgPauseServicePoints: ['正在进行的连接立即断开，恢复之前谁都不能访问。', '地址和设置保留，可以随时恢复。'],
    dlgPauseServiceYes: '暂停服务',
    toastServicePaused: '服务已暂停',
    toastServiceResumed: '服务已恢复，设备一分钟内会重新接上',
    toastResumeFailed: (msg) => '没有恢复：' + msg,
    dlgRemoveServiceTitle: (name) => `删除服务“${name}”？`,
    dlgRemoveServicePoints: (hasAddr) => [
      '正在进行的连接立即断开。',
      hasAddr ? '它的地址永久失效，以后重新添加会得到新地址。' : '以后需要时，要在设备上重新添加。',
      '不影响设备上的程序本身。',
    ],
    toastServiceRemoved: '服务已删除',
    dlgReaddressTitle: (name) => `更换“${name}”的地址？`,
    dlgReaddressPoints: [
      '旧地址立即失效，经由它的连接会断开。',
      '每个还在使用旧地址的人和应用，都需要换成新地址。',
      '旧地址无法恢复。',
    ],
    toastReaddressed: '地址已更换，旧地址不能再用',
    dlgNarrowTitle: (name, modeName) => `把“${name}”收紧为${modeName}？`,
    dlgNarrowPoints: (toPrivate) => [
      toPrivate ? '现在的地址永久失效，以后重新放宽会得到新地址。' : '地址会换成新的，以后只有你自己能打开，打开时要用你的 GitHub 账号登录。',
      '经由旧地址的连接会立即断开。',
      '在控制台里不能再放宽，需要到提供它的设备上操作。',
    ],
    dlgNarrowYes: '收紧访问范围',
    toastNarrowed: '访问范围已收紧',
    dlgLimitTitle: '限定可以连接的设备',
    dlgLimitLead: (currentlyAll) =>
      '取消勾选的设备会立即断开，不能再连接。之后要加回来，需要到提供服务的设备上操作。' +
      (currentlyAll ? '保存后，以后新登录的设备也不会自动获得权限。' : ''),
    dlgLimitLegend: '允许连接',
    dlgLimitEmpty: '账号里没有其他设备。保存后，以后登录的设备也不能连接。',
    toastAllowlistUpdated: '名单已更新',
    toastProbeOk: (latency) => `检查通过，用时 ${latency}`,
    toastProbeFail: (err) => `检查没有通过：${err}`,
    toastProbeError: (msg) => '检查没有完成：' + msg,
    keysSubBefore: '给脚本、服务器和 AI 助手使用。自己在电脑上登录时不需要密钥。用法见 ',
    keysSubLink: '命令与 API 说明',
    keysSubAfter: '。',
    keysCreateBtn: '创建密钥',
    keysLimitReached: (count) => `已经有 ${count} 把密钥，到了上限。请先吊销不用的。`,
    keysColName: '名称',
    keysColScopes: '权限',
    keysColExpiry: '有效期',
    keysColLastUsed: '最近使用',
    keysColActions: '操作',
    keysNeverExpires: '不过期',
    keysExpired: '已过期',
    keysExpiresIn: (left) => `${left}后到期`,
    keysUsedTimes: (n) => `共 ${n} 次`,
    keysNeverUsed: '没有使用过',
    keysRevokeAria: (name) => '吊销密钥 ' + name,
    keysCountSummary: (count, max) => `${count} / ${max} 把`,
    keysEmptyTitle: '还没有密钥',
    keysEmptyBody: '需要让脚本登录设备或读取状态时，再创建一把。',
    dlgCreateKeyTitle: '创建 API 密钥',
    dlgCreateKeyNameNote: '方便以后辨认用途。',
    dlgCreateKeyScopesLegend: '权限',
    dlgCreateKeyScopesNote: '任何密钥都不能放宽服务的访问范围，也不能管理密钥。',
    dlgCreateKeyTtlLabel: '有效期',
    dlgCreateKeyTtlNote: '到期后密钥失效，用它登录的设备不受影响。',
    dlgCreateKeyYes: '创建',
    dlgCreateKeyNoScopesErr: '请至少选择一项权限。',
    ttlOptions: [
      [3600, '1 小时'],
      [86400, '1 天'],
      [604800, '7 天'],
      [2592000, '30 天'],
      [0, '不过期'],
    ],
    secretCreatedTitle: '密钥已创建',
    secretSaveWarningTitle: '现在就保存，关闭后无法再次查看',
    secretSaveWarningBody: '它等同于这个账号的部分权限。不要写进代码仓库，也不要发到公开的地方。',
    secretCopyLabel: '密钥',
    secretEnrollHintBefore: '在脚本里登录设备：把密钥放进环境变量 WHALE_KEY，再运行 ',
    secretEnrollHintAfter: '。',
    secretApiHintBefore: '调用 API 时放进请求头：',
    secretApiHintCode: 'Authorization: Bearer 密钥',
    secretApiHintAfter: '。',
    secretDoneBtn: '我已保存，关闭',
    dlgDropKeyTitle: (name) => `吊销密钥“${name}”？`,
    dlgDropKeyPoints: ['使用它的脚本和程序立即失去权限。', '用它登录过的设备不受影响。', '无法撤销。'],
    toastKeyRevoked: '密钥已吊销',
    haveHeading: '你现在有的',
    haveNoPlan: '没有套餐',
    haveNoPlanBody: '你用的是这里每个账号都有的额度。',
    haveUntil: (date, left) => `到 ${date} 为止，还有 ${left}。`,
    haveForGood: '长期有效，由管理员开通。',
    haveAlone: (names) => `其中${names}是管理员给你单独设的。`,
    havePack: (left) => `流量包，还剩 ${left}`,
    havePackBody: (all, date) => `一共 ${all}，${date} 到期。`,
    limitUsed: (used, max) => `${used} / ${max}`,
    buyHeading: '可以买的套餐',
    buyIntro: '按月买，付款确认后马上生效，到期不会自动扣款。到期后回到每个账号都有的额度，已经登录的设备都留着。',
    buyNothing: '现在没有可以买的套餐和流量包。',
    offerHeading: '这里有的套餐',
    offerClosed: '这里不能在网上买套餐和流量包。想要的话，请联系管理这个门户的人给你开通。',
    offerClosedEmpty: '这里不能在网上买套餐和流量包。需要更多额度的话，请联系管理这个门户的人。',
    planPerMonth: ' / 月',
    planFreeName: 'Free',
    planFreeNote: '默认自带的基础额度，注册即可使用',
    planFreePrice: '免费',
    planFreeSub: '默认包含',
    planFreeBadge: '基础版',
    planFreeCurrent: '当前方案',
    planSpec: {
      devices: '设备数',
      services: '每设备服务',
      keys: 'API 密钥',
      streams: '单服务并发',
      quota: '每月流量',
      rate: '单流速率',
    },
    planInstead: (value) => `没有套餐时：${value}`,
    planRest: '其他的和没有套餐时一样。',
    planYours: '当前方案',
    planYoursForGood: '长期拥有此套餐，无需续费。',
    planBuyBtn: '购买',
    planRenewBtn: '续费',
    planSwitchBtn: '换成这个套餐',
    buyAria: (what, name) => `${what}：${name}`,
    packsHeading: '流量包',
    packsIntro: '每月的额度用完之后，接着用流量包。这个月没用完的，下个月还能用，到期为止。',
    packQuotaLabel: '包含流量',
    packBody: (size, days) => `${size}，买后 ${days} 天内有效。`,
    packUseless: '你现在的流量没有上限，用不到流量包。',
    dlgBuyTitle: (name) => `购买“${name}”`,
    dlgRenewTitle: (name) => `续费“${name}”`,
    dlgSwitchTitle: (name) => `换成“${name}”`,
    dlgBuyMonths: '买几个月',
    months: (n) => `${n} 个月`,
    dlgBuyChannel: '用什么付款',
    dlgBuyTotal: '一共',
    dlgBuyYes: '去付款',
    dlgBuyGateway: '接下来会打开支付平台的页面，付完款会回到这里。',
    ruleNew: '付款确认后马上生效，从那时算起。',
    ruleRenew: (name, date) => `你的“${name}”到 ${date} 为止，这次买的月数接在后面。`,
    ruleSwitch: (from, to) => `付款确认后马上换成“${to}”。“${from}”剩下的时间不会作废，按两个套餐的价钱折算成“${to}”的时间，加在后面。`,
    ruleGone: (from, to) => `你的“${from}”是长期有效的。换成“${to}”之后它就没有了，“${to}”到期也不会换回来。`,
    ruleAlone: (names) => `管理员给你单独设了：${names}。买套餐不会改变这些。`,
    rulePack: (days) => ['每月的额度用完之后才会用到它。', `买后 ${days} 天到期，到期时没用完的作废。`],
    payOpeningTitle: '正在打开付款页面',
    payOpeningBody: '如果没有自动打开，请点下面的按钮。',
    payOpeningBtn: '打开付款页面',
    payBadAddress: '付款页面的地址不对，没有打开。请联系管理这个门户的人。',
    backWaitingTitle: '正在等支付平台确认',
    backWaitingBody: '付完款之后一般几秒就好。确认了这里会自己更新，不要重复付款。',
    backPaidTitle: '付款已经确认',
    backPaidPlan: (title) => `你买的“${title}”已经生效。`,
    backPaidPack: (title) => `你买的“${title}”已经可以用了。`,
    backLateTitle: '还没有等到支付平台的确认',
    backLateBody: '如果你已经付了款，不要再付一次：支付平台确认之后会自动生效，过一会儿再来看。如果你没有付款，不用管这个订单。',
    backLateBtn: '再查一次',
    backLostTitle: '你的账号里没有这个订单',
    backLostBody: '它可能是用另一个账号下的。请换成那个账号登录再看。',
    ordersHeading: '最近的订单',
    ordersNone: '还没有订单。',
    ordersColWhat: '买了什么',
    ordersColAmount: '金额',
    ordersColState: '状态',
    ordersColTime: '下单时间',
    ordersPaidAt: (at) => `${at} 付款`,
    ordersPendingNote: '没有付款的订单不用管，想买的话重新买一次。已经付了款的，支付平台确认后会变成“已付款”。',
    svcColActions: '操作',
    svcDeleteShort: '删除',
    svcResumeShort: '恢复',
    svcPauseAria: (name) => `暂停服务 ${name}`,
    svcResumeAria: (name) => `恢复服务 ${name}`,
    svcDeleteAria: (name) => `删除服务 ${name}`,
    copyConnect: '复制连接命令',
    copyConnectAria: (name) => `复制连接 ${name} 的命令`,
    copyConnectToast: '连接命令已复制，在你的另一台设备上运行',
    homeAddDevice: '添加设备',
    homeAddDeviceClose: '收起',
    statOnline: (n) => `${n} 台在线`,
    statDevicesSub: (all, max) => `共 ${all} 台，最多 ${max} 台`,
    statReady: (n) => `${n} 个可以访问`,
    statServicesSub: (all) => `共 ${all} 个`,
    statAttention: '需要注意',
    statAttentionNone: '没有',
    statAttentionNoneSub: '设备和服务都正常',
    statAttentionCount: (n) => `${n} 项`,
    statAttentionSub: '列在下面',
    attentionTitle: '需要注意',
    attentionMore: (n) => `还有 ${n} 项，用“有问题”筛选查看`,
    homeSearch: '搜设备或服务的名字',
    homeFilterAria: '筛选设备',
    homeFilterAll: '全部',
    homeFilterOnline: '在线',
    homeFilterTrouble: '有问题',
    homeNoMatch: '没有符合的设备或服务。',
    homeClear: '清除筛选',
    devTabsAria: '这台设备的各页',
    devTabs: { overview: '概览', machine: '这台电脑', events: '记录', settings: '设置' },
    settingsRenameTitle: '改名',
    settingsRenameDesc: '命令里用名字指代这台设备，改名后写在脚本里的旧名字会失效。',
    sectionIdentity: '登记与连接',
    viewByDevice: '按设备',
    viewAllServices: '全部服务',
    homeFilterOffline: '离线',
    svcProbeShort: '探测',
    svcProbeAria: (name) => `探测服务 ${name}`,
    collapseDeviceAria: (name) => `折叠设备 ${name}`,
    expandDeviceAria: (name) => `展开设备 ${name}`,
    svcFlowClient: '访问端',
    svcFlowRelay: '鲸桥中继',
    svcFlowDevice: '提供服务的设备',
    svcFlowDirect: (n) => `${n} 台正在 QUIC 直连`,
    keysStatTotal: '已创建密钥',
    keysStatActive: '有效中',
    keysStatExpiring: '即将过期',
    keysStatUnused: '尚未使用',
    meRoleMember: '标准成员',
    meRoleAdmin: '门户管理员',
    meEndpointsHeading: '接入节点与配置',
    meHubUrl: '门户地址',
    meRelayAddr: '中继地址',
    meTunnelDomain: '网页隧道域名',
    shopTabPlans: '月付套餐',
    shopTabPlansSub: '按月提升设备数、并发与月度流量额度',
    shopTabDevices: '设备数扩容（年付）',
    shopTabDevicesSub: '按年叠加设备配额，到期不删除已有设备',
    shopTabPacks: '流量包（年有效期）',
    shopTabPacksSub: '月度额度用完自动接续，有效期内跨月结转',
    shopMonthlyBadge: '月付',
    shopYearlyBadge: '年付',
    shopAnnualValidBadge: (days) => (days >= 365 ? `${Math.round(days / 365)} 年有效` : `${days} 天有效`),
    haveExtraDevices: (n) => `含年付设备扩容 +${n} 台`,
    haveDevicePack: (n) => `年付设备扩容 +${n} 台`,
    haveDevicePackBody: (date, left) => `${date} 到期（剩余 ${left}）`,
    devOffersHeading: '购买额外设备数（年付）',
    devOffersIntro: '在你的基础额度或月付套餐之上直接叠加设备上限，按年计费，付款确认后立即生效。',
    devPerYear: ' / 年',
    devSlotsUnit: (n) => `+${n} 台设备`,
    dlgBuyYears: '购买年限',
    years: (n) => `${n} 年`,
    dlgBuyQty: '购买份数',
    qtyUnit: (n) => `${n} 份`,
    ruleDevicePack: (slots, days) => [
      `付款确认后立即增加 ${slots} 台设备额度，有效期 ${days} 天。`,
      '可与基础额度及月付套餐叠加；到期后已有设备保留，仅限制新增设备。',
    ],
    backPaidDevices: (title) => `你购买的“${title}”已到账，设备上限已立即增加。`,
    ordersColActions: '操作',
    orderResumePayBtn: '继续支付',
    orderCancelBtn: '取消',
    dlgResumePayTitle: (title) => `继续支付“${title}”`,
    dlgResumePayYes: '前往支付',
    dlgCancelOrderTitle: (title) => `取消待付款订单“${title}”？`,
    dlgCancelOrderPoints: ['取消后该订单将关闭，如需购买可随时重新下单。', '如果你已在支付平台扣款成功，到账后系统仍会自动为你开通。'],
    dlgCancelOrderYes: '确认取消订单',
    toastOrderCancelled: '订单已取消',
    paletteDevices: '设备',
    paletteServices: '服务',
  },
  en: {
    tabDevices: 'Devices & Services',
    tabTraffic: 'Traffic',
    tabKeys: 'API Keys',
    tabBilling: 'Plan & Usage',
    adminPortalLink: 'Admin',
    titles: {
      list: 'Devices & Services',
      traffic: 'Traffic',
      device: 'Device',
      service: 'Service',
      keys: 'API Keys',
      billing: 'Plan & Usage',
      me: 'Your account',
    },
    backToDevices: 'Devices & Services',
    missingTitle: (what) => `${what} not found`,
    missingBody: 'It may have been removed or does not belong to your account.',
    missingBtn: 'Back to Devices & Services',
    missingDeviceWord: 'Device',
    missingServiceWord: 'Service',
    usageDevices: 'Devices',
    usageServices: 'Services',
    usageServicesMax: (max) => `Up to ${max} per device`,
    usageTraffic: (period) => `${period} traffic`,
    usageQuotaAria: 'Monthly traffic usage',
    usageQuotaHint: 'Up + down combined; resets monthly (UTC)',
    usageUnlimitedHint: 'Up + down combined; no quota limit',
    usageSpare: (left) => `Plus ${left} left in traffic packs`,
    usageMore: 'See plan & usage',
    quotaExhaustedTitle: 'Monthly traffic quota reached',
    quotaExhaustedBody: 'All forwarding is paused until next month (UTC). Device sign-ins remain intact.',
    quotaBuyHint: 'If you buy a traffic pack, or a plan with more traffic, forwarding resumes as soon as the payment is confirmed.',
    quotaOnPacksTitle: 'Monthly quota used up; now using your traffic packs',
    quotaOnPacksBody: (left) =>
      `${left} left in your packs, and services keep working. Once the packs are used up too, all forwarding is paused until next month (UTC).`,
    svcColName: 'Service',
    svcColState: 'Status',
    svcColWho: 'Access',
    svcColAddress: 'Address',
    svcColTraffic: 'Traffic',
    svcStreamsCount: (n) => `${n} streams`,
    svcDirectCount: (n) => `, ${n} direct`,
    noPublicAddress: 'No external URL',
    copyAddress: 'Copy URL',
    copyAddressAria: (name) => `Copy address for ${name}`,
    copySecretToast: 'Address copied. Treat it like a password and share only with trusted peers.',
    noServicesYet: 'No services exposed yet.',
    addServiceSummary: 'Add a service',
    addServiceIntro: (deviceName) =>
      `Services can only be added directly on "${deviceName}"—the console cannot open new ports. Run in its terminal, for example:`,
    addServiceFooterBefore: 'Expose Orca, SSH, a port 3000 web app, or a port 5432 TCP service. Run ',
    addServiceFooterAfter: ' for all templates.',
    addServiceScenariosLink: 'View full usage scenarios →',
    manageDeviceAria: (name) => `Manage device ${name}`,
    addAnotherDevice: 'Add another device',
    addFirstDeviceTitle: 'Add your first device',
    addFirstDeviceLead: 'Complete these three steps and your device and services will appear here automatically.',
    stepInstallTitle: 'Install whale',
    stepInstallBody: 'Open a terminal on the host machine (macOS or Linux). No administrator rights needed.',
    stepInstallWinBefore: 'On Windows, download the ',
    stepInstallWinOr: ' or ',
    stepInstallWinAfter: ' binary.',
    stepLoginTitle: 'Sign in this device',
    stepLoginBody: 'Open a new terminal, run the command below, verify the code in your browser, and approve.',
    stepLoginRelay: (relay) => `The device needs outbound TCP access to ${relay}.`,
    stepExposeTitle: 'Expose a service',
    stepExposeBody: 'Pick the command that matches your workload, or use your own port:',
    stepExposeCombinedBefore: 'You can also combine steps 2 and 3, e.g. ',
    stepExposeCombinedAfter: ' or ',
    vacantBannerTitle: 'No machine is currently signed in to this slot',
    vacantBannerBody: 'Services and addresses are preserved. Sign in again on the original machine, or enroll another machine with the same name and approve replacement.',
    factState: 'Status',
    factSystem: 'Platform',
    factVersion: 'whale version',
    factRtt: 'Relay RTT',
    factJoined: 'Enrolled',
    factCertExpiry: 'Certificate expiry',
    factDeviceId: 'Device ID',
    meLead:
      'The hub keeps the time, source IP and browser of your first and latest sign-in with GitHub on the web, and a few things from your GitHub profile that anyone can see. You and the administrators of this hub can see them. Other accounts cannot.',
    meElsewhere: 'What is known about each computer, and what happened to it, is on the page of that device.',
    sectionServices: 'Services',
    sectionDisableDevice: 'Disable this device',
    revokeKeyTitle: 'Revoke key',
    revokeKeyDesc: 'Disconnects immediately. The device slot, services, and addresses remain until you sign in again. Do this first if a device is lost.',
    revokeKeyBtn: 'Revoke key',
    removeDeviceTitle: 'Remove device',
    removeDeviceDesc: 'Permanently deletes this device along with all of its services and addresses.',
    removeDeviceBtn: 'Remove device',
    sectionHowToAccess: 'How to connect',
    sectionWhoCanAccess: 'Access control',
    sectionRuntime: 'Runtime & diagnostics',
    sectionDelete: 'Danger zone',
    connectPrimaryHeading: 'Connect from another device in your account',
    connectSecondaryHeading: 'Or connect privately from another device',
    connectDesc: 'Run on any device signed in to the same account to open a local loopback port. Pass --listen 127.0.0.1:<port> to fix the port.',
    connectHttpPrivateDesc: 'Run on any device signed in to the same account to bind this web service to local port 18080.',
    connectSshHint: 'Connect directly via SSH ProxyCommand (replace <user>):',
    connectSshGenericSummary: 'Using SSH over this TCP service? View ProxyCommand & ~/.ssh/config',
    connectSshUserPlaceholder: 'user',
    connectSshConfigSummary: 'Add to ~/.ssh/config (enables ssh, scp, rsync & Remote-SSH editors)',
    connectOrcaHint: 'Orca quick pairing: run on the host computer to generate a pairing link or mobile QR code:',
    connectHttpPrivateHint: 'Once the local port is open, browse or curl http://127.0.0.1:18080.',
    addressAriaVisible: 'Address',
    addressAriaHidden: 'Address (secret token hidden)',
    addressCopied: 'Address copied',
    addressSecretDesc: 'This URL acts as a password: anyone holding it can connect. Share only with trusted peers and paste into a WebSocket-capable app.',
    addressLoginDesc: 'Only you can open it: open it in any browser and sign in with your GitHub account. Anyone who signs in with their own account is refused.',
    addressPublicDesc: 'Open to anyone on the internet. Ensure the service itself has solid authentication.',
    addressSecretTlsNote: 'WSS TLS terminates at the relay; the app should verify peers and encrypt sensitive content itself.',
    addressHttpTlsNote: 'HTTPS terminates at the relay, which forwards plaintext HTTP like a standard reverse proxy.',
    rotateAddressBtn: 'Rotate URL',
    noWebDomainSuffix: '. Unavailable because this hub has no web domain configured',
    currentModeTag: 'Current mode',
    tightenToThis: 'Tighten to this',
    tightenAria: (name) => `Tighten access to ${name}`,
    tcpOnlyPrivateNote: 'TCP services currently support private access only.',
    widenOnDeviceNote: (deviceName) =>
      `To widen access, run the command above directly on "${deviceName}". The console and API keys can only tighten access.`,
    widenAfterTightenNote: 'Once tightened, widening again requires running a command on the host device.',
    allowedDevicesHeading: (reachText) => `Allowed devices: ${reachText}`,
    allowedDevicesDesc: 'Controls which devices in your account may connect via whale connect.',
    tightenAllowlistBtn: 'Restrict list',
    allowMoreHint: (deviceName) =>
      `To allow more devices, run on "${deviceName}" (replace all with comma-separated device names if desired):`,
    factProto: 'Protocol',
    factActiveStreams: 'Active streams',
    factActiveStreamsMore: (waiting, max) => `${waiting} queued · max ${max} concurrent`,
    factIdleStreams: 'Idle slots',
    factIdleUnverified: (n) => `${n} pending check`,
    factIdlePrewarmed: 'Pre-warmed for incoming connections',
    factDirect: 'Connected directly',
    factTotalStreams: 'Total streams',
    factTrafficUp: 'Sent to device',
    factTrafficDown: 'From device',
    factLastProbe: 'Last probe',
    probeOk: 'Passed',
    probeFail: 'Failed',
    probeNever: 'Not probed yet',
    probeLatency: (at, latency) => `${at} · ${latency}`,
    probeErrorAt: (at, err) => (err ? `${at} · ${err}` : at),
    factLastError: 'Last error',
    noRecord: 'None recorded',
    factAddedAt: 'Created',
    factServiceId: 'Service ID',
    probeExplain: 'End-to-end probe: the relay dials through the device to the local target without sending application data.',
    probeBusy: 'Probing…',
    probeBtn: 'Run probe',
    deleteServiceTitle: 'Delete service',
    deleteServiceDesc: 'Permanently invalidates its address and cannot be undone. Use “Pause” to stop access temporarily.',
    deleteServiceBtn: 'Delete service',
    resumeServiceBtn: 'Resume service',
    dlgRenameDeviceTitle: 'Rename device',
    dlgNameLabel: 'Name',
    dlgRenameDeviceNote: 'Used in CLI commands such as whale connect device/service. Scripts referencing the old name will need updating.',
    toastRenamed: 'Name updated',
    dlgRevokeDeviceTitle: (name) => `Revoke key for "${name}"?`,
    dlgRevokeDevicePoints: [
      'This device disconnects immediately and its current key stops working.',
      'The device slot, services, and addresses are preserved.',
      ['To restore access, run ', ' on that machine and approve it.'],
      'Another machine signing in with the same name can also take over this slot upon your approval.',
    ],
    toastDeviceRevoked: 'Key revoked and device disconnected',
    dlgRemoveDeviceTitle: (name) => `Remove "${name}"?`,
    dlgRemoveDevicePoints: (count, names) => [
      'The device disconnects immediately and leaves your account.',
      count ? `Its ${count} service(s) (${names}) will be deleted and their addresses permanently invalidated.` : 'It has no services.',
      'This cannot be undone. The whale binary on that machine is not uninstalled.',
    ],
    toastDeviceRemoved: 'Device removed',
    dlgRenameServiceTitle: 'Rename service',
    dlgRenameServiceNote: 'Must start with a lowercase letter and use only lowercase letters, digits, and hyphens. External URLs stay unchanged; whale connect uses the new name.',
    dlgPauseServiceTitle: (name) => `Pause "${name}"?`,
    dlgPauseServicePoints: ['Active connections drop immediately and new ones are refused until resumed.', 'Addresses and settings are preserved.'],
    dlgPauseServiceYes: 'Pause service',
    toastServicePaused: 'Service paused',
    toastServiceResumed: 'Service resumed—the device will reconnect within a minute',
    toastResumeFailed: (msg) => 'Could not resume: ' + msg,
    dlgRemoveServiceTitle: (name) => `Delete service "${name}"?`,
    dlgRemoveServicePoints: (hasAddr) => [
      'Active connections drop immediately.',
      hasAddr ? 'Its URL becomes permanently invalid; adding it again later generates a new URL.' : 'To expose it again later, re-add it on the host device.',
      'The program running on your device is not affected.',
    ],
    toastServiceRemoved: 'Service deleted',
    dlgReaddressTitle: (name) => `Rotate URL for "${name}"?`,
    dlgReaddressPoints: [
      'The old address stops working immediately and active connections drop.',
      'Every person or app using the old URL must switch to the new one.',
      'The old address cannot be recovered.',
    ],
    toastReaddressed: 'URL rotated; the old address is now invalid',
    dlgNarrowTitle: (name, modeName) => `Tighten "${name}" to ${modeName}?`,
    dlgNarrowPoints: (toPrivate) => [
      toPrivate ? 'The current URL becomes permanently invalid; widening later generates a new one.' : 'The address changes to a new one, and from then on only you can open it, signing in with your GitHub account.',
      'Connections through the previous address will disconnect immediately.',
      'You cannot widen access again from the console—only on the host device.',
    ],
    dlgNarrowYes: 'Tighten access',
    toastNarrowed: 'Access tightened',
    dlgLimitTitle: 'Restrict allowed devices',
    dlgLimitLead: (currentlyAll) =>
      'Unchecked devices disconnect immediately. Adding devices back later requires running a command on the host device.' +
      (currentlyAll ? ' Future devices will not automatically gain access once saved.' : ''),
    dlgLimitLegend: 'Allowed devices',
    dlgLimitEmpty: 'There are no other devices in your account. Saving will block future devices too.',
    toastAllowlistUpdated: 'Allowlist updated',
    toastProbeOk: (latency) => `Probe passed in ${latency}`,
    toastProbeFail: (err) => `Probe failed: ${err}`,
    toastProbeError: (msg) => 'Probe could not complete: ' + msg,
    keysSubBefore: 'For scripts, servers, and AI assistants. You do not need an API key to sign in interactively. See the ',
    keysSubLink: 'CLI & API guide',
    keysSubAfter: '.',
    keysCreateBtn: 'Create key',
    keysLimitReached: (count) => `You already have ${count} keys (the limit). Revoke an unused key first.`,
    keysColName: 'Name',
    keysColScopes: 'Permissions',
    keysColExpiry: 'Expires',
    keysColLastUsed: 'Last used',
    keysColActions: 'Actions',
    keysNeverExpires: 'Never',
    keysExpired: 'Expired',
    keysExpiresIn: (left) => `in ${left}`,
    keysUsedTimes: (n) => `${n} uses`,
    keysNeverUsed: 'Never used',
    keysRevokeAria: (name) => `Revoke key ${name}`,
    keysCountSummary: (count, max) => `${count} / ${max} keys`,
    keysEmptyTitle: 'No API keys yet',
    keysEmptyBody: 'Create a key when you want a script or server to enroll unattended or query status.',
    dlgCreateKeyTitle: 'Create API key',
    dlgCreateKeyNameNote: 'Helps you identify where this key is used.',
    dlgCreateKeyScopesLegend: 'Permissions',
    dlgCreateKeyScopesNote: 'No API key can widen service access or manage other API keys.',
    dlgCreateKeyTtlLabel: 'Validity',
    dlgCreateKeyTtlNote: 'Devices enrolled with this key keep working after the key expires.',
    dlgCreateKeyYes: 'Create',
    dlgCreateKeyNoScopesErr: 'Select at least one permission.',
    ttlOptions: [
      [3600, '1 hour'],
      [86400, '1 day'],
      [604800, '7 days'],
      [2592000, '30 days'],
      [0, 'Never'],
    ],
    secretCreatedTitle: 'API key created',
    secretSaveWarningTitle: 'Save this secret now—it cannot be viewed again',
    secretSaveWarningBody: 'It grants account permissions. Never commit it to source control or post it publicly.',
    secretCopyLabel: 'API key',
    secretEnrollHintBefore: 'To enroll a machine unattended, pass it in WHALE_KEY and run ',
    secretEnrollHintAfter: '.',
    secretApiHintBefore: 'For API requests, send the header: ',
    secretApiHintCode: 'Authorization: Bearer <key>',
    secretApiHintAfter: '.',
    secretDoneBtn: 'I saved it, close',
    dlgDropKeyTitle: (name) => `Revoke key "${name}"?`,
    dlgDropKeyPoints: ['Scripts and tools using this key lose access immediately.', 'Devices enrolled with it are unaffected.', 'This cannot be undone.'],
    toastKeyRevoked: 'API key revoked',
    haveHeading: 'What you have now',
    haveNoPlan: 'No plan',
    haveNoPlanBody: 'You have what every account here gets.',
    haveUntil: (date, left) => `Until ${date}, ${left} left.`,
    haveForGood: 'No end date. Given to you by an administrator.',
    haveAlone: (names) => `Set for you alone by an administrator: ${names}.`,
    havePack: (left) => `Traffic pack, ${left} left`,
    havePackBody: (all, date) => `${all} in total, expires ${date}.`,
    limitUsed: (used, max) => `${used} / ${max}`,
    buyHeading: 'Plans you can buy',
    buyIntro:
      'Paid by the month, and yours as soon as the payment is confirmed. You are never charged automatically. When a plan ends you are back to what every account gets, and devices already signed in stay.',
    buyNothing: 'There are no plans or traffic packs to buy right now.',
    offerHeading: 'Plans on this hub',
    offerClosed: 'Plans and traffic packs cannot be bought online here. To get one, ask whoever runs this hub.',
    offerClosedEmpty: 'Plans and traffic packs cannot be bought online here. If you need more, ask whoever runs this hub.',
    planPerMonth: ' / month',
    planFreeName: 'Free',
    planFreeNote: 'Included by default for every account, ready to use',
    planFreePrice: 'Free',
    planFreeSub: 'Included',
    planFreeBadge: 'Default',
    planFreeCurrent: 'Current plan',
    planSpec: {
      devices: 'Devices',
      services: 'Services / device',
      keys: 'API keys',
      streams: 'Streams / service',
      quota: 'Monthly traffic',
      rate: 'Speed / stream',
    },
    planInstead: (value) => `Without a plan: ${value}`,
    planRest: 'Everything else is the same as without a plan.',
    planYours: 'Current plan',
    planYoursForGood: 'Active with no end date, no renewal needed.',
    planBuyBtn: 'Buy',
    planRenewBtn: 'Renew',
    planSwitchBtn: 'Switch to this plan',
    buyAria: (what, name) => `${what}: ${name}`,
    packsHeading: 'Traffic packs',
    packsIntro: 'A pack is used once your traffic for the month runs out. What is left carries over to the next month, until the pack expires.',
    packQuotaLabel: 'Included traffic',
    packBody: (size, days) => `${size}, valid for ${days} ${days === 1 ? 'day' : 'days'} after you buy it.`,
    packUseless: 'Your traffic has no limit at the moment, so you do not need a pack.',
    dlgBuyTitle: (name) => `Buy ${name}`,
    dlgRenewTitle: (name) => `Renew ${name}`,
    dlgSwitchTitle: (name) => `Switch to ${name}`,
    dlgBuyMonths: 'How many months',
    months: (n) => (n === 1 ? '1 month' : `${n} months`),
    dlgBuyChannel: 'How to pay',
    dlgBuyTotal: 'Total',
    dlgBuyYes: 'Go to payment',
    dlgBuyGateway: 'The payment page opens next. You come back here once you have paid.',
    ruleNew: 'It starts as soon as the payment is confirmed.',
    ruleRenew: (name, date) => `Your ${name} runs until ${date}. The months you buy now are added after that.`,
    ruleSwitch: (from, to) =>
      `You move to ${to} as soon as the payment is confirmed. The time left on ${from} is not lost: it is converted into time on ${to}, in proportion to the two prices.`,
    ruleGone: (from, to) => `Your ${from} has no end date. If you switch to ${to} you lose it, and it does not come back when ${to} ends.`,
    ruleAlone: (names) => `An administrator set these for you alone: ${names}. Buying a plan does not change them.`,
    rulePack: (days) => [
      'It is only used once your traffic for the month runs out.',
      `It expires ${days} ${days === 1 ? 'day' : 'days'} after you buy it, and whatever is left then is gone.`,
    ],
    payOpeningTitle: 'Opening the payment page',
    payOpeningBody: 'If it does not open by itself, use the button below.',
    payOpeningBtn: 'Open the payment page',
    payBadAddress: 'The address of the payment page is not valid, so it was not opened. Please tell whoever runs this hub.',
    backWaitingTitle: 'Waiting for the payment to be confirmed',
    backWaitingBody: 'This usually takes a few seconds after you pay. The page updates by itself, so please do not pay twice.',
    backPaidTitle: 'Payment confirmed',
    backPaidPlan: (title) => `What you bought is active: ${title}.`,
    backPaidPack: (title) => `What you bought is ready to use: ${title}.`,
    backLateTitle: 'The payment has not been confirmed yet',
    backLateBody:
      'If you have paid, do not pay again: what you bought becomes active once the payment is confirmed, so check back in a while. If you did not pay, you can ignore this order.',
    backLateBtn: 'Check again',
    backLostTitle: 'This order is not in your account',
    backLostBody: 'It may have been placed with another account. Sign in with that account to see it.',
    ordersHeading: 'Recent orders',
    ordersNone: 'No orders yet.',
    ordersColWhat: 'Item',
    ordersColAmount: 'Amount',
    ordersColState: 'Status',
    ordersColTime: 'Ordered',
    ordersPaidAt: (at) => `Paid ${at}`,
    ordersPendingNote: 'You can ignore orders you did not pay for, and simply buy again. Orders you did pay for change to “Paid” once the payment is confirmed.',
    svcColActions: 'Actions',
    svcDeleteShort: 'Delete',
    svcResumeShort: 'Resume',
    svcPauseAria: (name) => `Pause service ${name}`,
    svcResumeAria: (name) => `Resume service ${name}`,
    svcDeleteAria: (name) => `Delete service ${name}`,
    copyConnect: 'Copy connect command',
    copyConnectAria: (name) => `Copy the command that connects to ${name}`,
    copyConnectToast: 'Command copied. Run it on another device of yours',
    homeAddDevice: 'Add device',
    homeAddDeviceClose: 'Close',
    statOnline: (n) => `${n} online`,
    statDevicesSub: (all, max) => `${all} in all, up to ${max}`,
    statReady: (n) => `${n} reachable`,
    statServicesSub: (all) => `${all} in all`,
    statAttention: 'Needs attention',
    statAttentionNone: 'Nothing',
    statAttentionNoneSub: 'Devices and services are fine',
    statAttentionCount: (n) => `${n} ${n === '1' ? 'item' : 'items'}`,
    statAttentionSub: 'Listed below',
    attentionTitle: 'Needs attention',
    attentionMore: (n) => `${n} more: filter by “With problems” to see them`,
    homeSearch: 'Search devices or services by name',
    homeFilterAria: 'Filter devices',
    homeFilterAll: 'All',
    homeFilterOnline: 'Online',
    homeFilterTrouble: 'With problems',
    homeNoMatch: 'No device or service matches.',
    homeClear: 'Clear filter',
    devTabsAria: 'Pages of this device',
    devTabs: { overview: 'Overview', machine: 'This computer', events: 'History', settings: 'Settings' },
    settingsRenameTitle: 'Rename',
    settingsRenameDesc: 'Commands refer to the device by name. Scripts that use the old name stop working after a rename.',
    sectionIdentity: 'Enrolment and connection',
    viewByDevice: 'By device',
    viewAllServices: 'All services',
    homeFilterOffline: 'Offline',
    svcProbeShort: 'Probe',
    svcProbeAria: (name) => `Probe service ${name}`,
    collapseDeviceAria: (name) => `Collapse device ${name}`,
    expandDeviceAria: (name) => `Expand device ${name}`,
    svcFlowClient: 'Visitor',
    svcFlowRelay: 'WhaleBridge Relay',
    svcFlowDevice: 'Host device',
    svcFlowDirect: (n) => `${n} direct via QUIC`,
    keysStatTotal: 'Total keys',
    keysStatActive: 'Active',
    keysStatExpiring: 'Expiring soon',
    keysStatUnused: 'Never used',
    meRoleMember: 'Member',
    meRoleAdmin: 'Hub Admin',
    meEndpointsHeading: 'Hub & Relay endpoints',
    meHubUrl: 'Hub URL',
    meRelayAddr: 'Relay address',
    meTunnelDomain: 'Web tunnel domain',
    shopTabPlans: 'Monthly Plans',
    shopTabPlansSub: 'Boost devices, concurrency & monthly quota',
    shopTabDevices: 'Extra Devices (Yearly)',
    shopTabDevicesSub: 'Stack additional device slots billed annually',
    shopTabPacks: 'Traffic Packs (1-Year)',
    shopTabPacksSub: 'Carry over across months when monthly quota runs out',
    shopMonthlyBadge: 'Monthly',
    shopYearlyBadge: 'Yearly',
    shopAnnualValidBadge: (days) => (days >= 365 ? `${Math.round(days / 365)}-year validity` : `${days}-day validity`),
    haveExtraDevices: (n) => `Includes +${n} annual device slot(s)`,
    haveDevicePack: (n) => `Annual device add-on (+${n} slots)`,
    haveDevicePackBody: (date, left) => `Expires ${date} (${left} left)`,
    devOffersHeading: 'Buy extra device slots (Yearly)',
    devOffersIntro: 'Stacks directly on top of your base or plan device limit. Billed annually and active immediately upon payment.',
    devPerYear: ' / year',
    devSlotsUnit: (n) => `+${n} devices`,
    dlgBuyYears: 'Duration (years)',
    years: (n) => (n === 1 ? '1 year' : `${n} years`),
    dlgBuyQty: 'Quantity',
    qtyUnit: (n) => `${n}×`,
    ruleDevicePack: (slots, days) => [
      `Adds +${slots} device slot(s) immediately upon confirmation, valid for ${days} days.`,
      'Stacks with base limits and monthly plans; existing devices stay even after expiry.',
    ],
    backPaidDevices: (title) => `Your order “${title}” is active and your device limit has been increased.`,
    ordersColActions: 'Actions',
    orderResumePayBtn: 'Pay now',
    orderCancelBtn: 'Cancel',
    dlgResumePayTitle: (title) => `Resume payment for “${title}”`,
    dlgResumePayYes: 'Proceed to pay',
    dlgCancelOrderTitle: (title) => `Cancel pending order “${title}”?`,
    dlgCancelOrderPoints: ['The unpaid order will be closed. You can place a new order anytime.', 'If you already completed payment at the gateway, your purchase will still be credited once confirmed.'],
    dlgCancelOrderYes: 'Cancel order',
    toastOrderCancelled: 'Order cancelled',
    paletteDevices: 'Devices',
    paletteServices: 'Services',
  },
}
