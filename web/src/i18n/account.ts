// Personal console (/app) i18n strings. Loaded exclusively by /app.
import type { Locale } from '@/lib/locale'

export interface AccountMessages {
  tabDevices: string
  tabKeys: string
  adminPortalLink: string
  titles: { list: string; device: string; service: string; keys: string }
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
  quotaExhaustedTitle: string
  quotaExhaustedBody: string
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
}

export const ACCOUNT_MESSAGES: Record<Locale, AccountMessages> = {
  zh: {
    tabDevices: '设备与服务',
    tabKeys: 'API 密钥',
    adminPortalLink: '管理后台',
    titles: { list: '设备与服务', device: '设备', service: '服务', keys: 'API 密钥' },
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
    quotaExhaustedTitle: '本月的流量额度已经用完',
    quotaExhaustedBody: '全部服务停止转发，下个月（按 UTC 计算）自动恢复。设备的登录不受影响。',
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
  },
  en: {
    tabDevices: 'Devices & Services',
    tabKeys: 'API Keys',
    adminPortalLink: 'Admin',
    titles: { list: 'Devices & Services', device: 'Device', service: 'Service', keys: 'API Keys' },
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
    quotaExhaustedTitle: 'Monthly traffic quota reached',
    quotaExhaustedBody: 'All forwarding is paused until next month (UTC). Device sign-ins remain intact.',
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
  },
}
