// Device approval (/link) i18n strings. Loaded exclusively by /link.
import type { Locale } from '@/lib/locale'

export interface ApproveMessages {
  footerNote: string
  noscript: string
  networkErr: string
  changedNotice: string
  enterCodeTitle: string
  enterCodeLeadBefore: string
  enterCodeLeadAfter: string
  codeLabel: string
  codeInvalid: string
  continueBtn: string
  readingTitle: string
  signInTitle: string
  signInLead: string
  expiredTitle: string
  expiredDefault: string
  expiredHint: string
  enterAnotherCode: string
  unreadableTitle: string
  approvedTitle: string
  approvedBody: (name: string) => string
  refusedTitle: string
  refusedBody: string
  reviewTitle: string
  codeHeading: string
  codeMustMatch: string
  rowAccount: string
  switchAccountBtn: string
  switchAccountFailed: (msg: string) => string
  rowDeviceClaims: string
  rowSystem: string
  rowVersion: string
  rowFrom: string
  rowFromSame: string
  rowFromDifferent: string
  rowExpiresAt: string
  countdownLeft: (mmss: string) => string
  stepEnter: string
  stepReview: string
  stepDone: string
  originSamePill: string
  originDiffPill: string
  grantSummary: string
  phishingTitle: string
  phishingBody: string
  confirmTakeover: (name: string) => string
  confirmFill: (name: string) => string
  refuseBtn: string
  approveTakeoverBtn: string
  approveFillBtn: string
  approveNewBtn: string
  recheckBtn: string
  outcomeBlockedTitle: string
  outcomeNewTitle: (name: string) => string
  outcomeRenamedNote: (requested: string, assigned: string) => string
  outcomeNewSafe: string
  outcomeFillTitle: (name: string) => string
  outcomeFillDesc: string
  outcomeTakeoverTitle: (name: string) => string
  outcomeTakeoverOnline: string
  outcomeTakeoverOffline: string
  outcomeServicesLead: (count: number) => string
  outcomeServicesAria: string
  outcomeServicesNote: string
  outcomeNoServices: string
}

export const APPROVE_MESSAGES: Record<Locale, ApproveMessages> = {
  zh: {
    footerNote: '只批准你自己刚刚发起的登录',
    noscript: '批准设备需要启用 JavaScript。',
    networkErr: '连不上门户，请检查网络后重试。',
    changedNotice: '你查看期间，账号里的设备有了变化，批准的结果和刚才显示的不同了。请重新核对。',
    enterCodeTitle: '输入验证码',
    enterCodeLeadBefore: '在要登录的设备上运行 ',
    enterCodeLeadAfter: '，终端里会显示一个验证码。',
    codeLabel: '验证码',
    codeInvalid: '验证码是 8 位字母和数字，形如 ABCD-EFGH。',
    continueBtn: '继续',
    readingTitle: '正在读取这次登录…',
    signInTitle: '先登录你的账号',
    signInLead: '登录后会回到这里，你再决定是否批准这台设备。',
    expiredTitle: '这个验证码不能用了',
    expiredDefault: '它已经过期。',
    expiredHint: '验证码 10 分钟内有效，只能处理一次。需要继续的话，在终端里重新运行 whale login。',
    enterAnotherCode: '输入另一个验证码',
    unreadableTitle: '暂时读取不到这次登录',
    approvedTitle: '已批准，请回到终端',
    approvedBody: (name) => `“${name}”正在完成登录，稍后会出现在控制台里。这个页面可以关闭。`,
    refusedTitle: '已拒绝',
    refusedBody: '这台设备没有获得你账号的任何权限。这个页面可以关闭。',
    reviewTitle: '要让这台设备登录你的账号吗？',
    codeHeading: '验证码',
    codeMustMatch: '必须和你终端里显示的完全一致',
    rowAccount: '你的账号',
    switchAccountBtn: '切换账号',
    switchAccountFailed: (msg) => '未能退出当前账号：' + msg,
    rowDeviceClaims: '设备自称',
    rowSystem: '系统',
    rowVersion: 'whale 版本',
    rowFrom: '请求来自',
    rowFromSame: '和你现在的网络地址相同',
    rowFromDifferent: '和你现在的网络地址不同。你在远程机器上运行 whale login 时这是正常的，否则请拒绝。',
    rowExpiresAt: '有效期至',
    countdownLeft: (mmss) => `剩余 ${mmss}`,
    stepEnter: '输入验证码',
    stepReview: '核对设备',
    stepDone: '完成',
    originSamePill: '同一网络',
    originDiffPill: '远程设备',
    grantSummary: '批准后，这台设备能看到你账号里的设备和服务，能连接允许它访问的私有服务，也能提供自己的服务并决定谁可以访问。',
    phishingTitle: '不是你自己发起的，请拒绝',
    phishingBody: '只有你刚刚亲手运行了 whale login 才应该批准。别人发来的链接或验证码，一律拒绝。',
    confirmTakeover: (name) => `我确认用这台机器取代“${name}”`,
    confirmFill: (name) => `我确认这台机器接替“${name}”`,
    refuseBtn: '拒绝',
    approveTakeoverBtn: '批准，替换原来的机器',
    approveFillBtn: '批准，接替这个位置',
    approveNewBtn: '批准，新增这台设备',
    recheckBtn: '处理好了，重新检查',
    outcomeBlockedTitle: '现在不能批准',
    outcomeNewTitle: (name) => `批准后，账号里新增一台设备“${name}”`,
    outcomeRenamedNote: (requested, assigned) =>
      `“${requested}”这个名字已经被你的另一台设备使用，所以新设备叫“${assigned}”。如果它们是同一台，请拒绝，并在终端里运行 whale login --replace。`,
    outcomeNewSafe: '现有的设备和服务不受影响。',
    outcomeFillTitle: (name) => `批准后，这台机器成为你现有的设备“${name}”`,
    outcomeFillDesc: '这个位置现在没有机器登录：它原来的密钥已被吊销，或者已经退出登录。',
    outcomeTakeoverTitle: (name) => `批准后，这台机器取代你现有的设备“${name}”`,
    outcomeTakeoverOnline: '原来的那台机器此刻在线。它会立即断开，密钥失效。',
    outcomeTakeoverOffline: '原来的那台机器的密钥立即失效。',
    outcomeServicesLead: (count) => `它会接手下面 ${count} 个服务，连同它们现有的地址：`,
    outcomeServicesAria: '会接手的服务',
    outcomeServicesNote: '持有这些地址的人以后连到的就是这台机器。',
    outcomeNoServices: '这个位置上没有服务。',
  },
  en: {
    footerNote: 'Only approve sign-ins you just initiated yourself',
    noscript: 'Approving a device requires JavaScript.',
    networkErr: 'Cannot reach the hub. Check your network and retry.',
    changedNotice: 'Your account’s devices changed while you were reviewing this request, so the outcome differs. Please review again.',
    enterCodeTitle: 'Enter verification code',
    enterCodeLeadBefore: 'Run ',
    enterCodeLeadAfter: ' on the device you want to sign in; your terminal will display a verification code.',
    codeLabel: 'Verification code',
    codeInvalid: 'Enter an 8-character code such as ABCD-EFGH.',
    continueBtn: 'Continue',
    readingTitle: 'Loading sign-in request…',
    signInTitle: 'Sign in first',
    signInLead: 'You will return here right after signing in to approve or refuse this device.',
    expiredTitle: 'This code is no longer valid',
    expiredDefault: 'It has expired.',
    expiredHint: 'Codes are valid for 10 minutes and can only be handled once. Run whale login again in your terminal to get a new one.',
    enterAnotherCode: 'Enter another code',
    unreadableTitle: 'Cannot load this sign-in request',
    approvedTitle: 'Approved—return to your terminal',
    approvedBody: (name) => `"${name}" is finishing sign-in and will appear in your console shortly. You may close this tab.`,
    refusedTitle: 'Refused',
    refusedBody: 'This device was granted no access to your account. You may close this tab.',
    reviewTitle: 'Allow this device to sign in to your account?',
    codeHeading: 'Verification code',
    codeMustMatch: 'Must match the code shown in your terminal exactly',
    rowAccount: 'Your account',
    switchAccountBtn: 'Switch account',
    switchAccountFailed: (msg) => 'Could not sign out current account: ' + msg,
    rowDeviceClaims: 'Device name',
    rowSystem: 'Platform',
    rowVersion: 'whale version',
    rowFrom: 'Request origin',
    rowFromSame: 'Matches your current network address',
    rowFromDifferent: 'Differs from your current network address. Normal when running whale login on a remote machine—otherwise refuse.',
    rowExpiresAt: 'Expires at',
    countdownLeft: (mmss) => `${mmss} left`,
    stepEnter: 'Enter code',
    stepReview: 'Verify device',
    stepDone: 'Done',
    originSamePill: 'Same network',
    originDiffPill: 'Remote host',
    grantSummary: 'Once approved, this device can view devices and services in your account, connect to private services it is allowed to reach, and expose its own services.',
    phishingTitle: 'Did not start this yourself? Refuse it',
    phishingBody: 'Only approve if you just ran whale login yourself. Refuse any link or code sent to you by someone else.',
    confirmTakeover: (name) => `I confirm replacing "${name}" with this machine`,
    confirmFill: (name) => `I confirm this machine taking over the vacant slot "${name}"`,
    refuseBtn: 'Refuse',
    approveTakeoverBtn: 'Approve & replace device',
    approveFillBtn: 'Approve & take over slot',
    approveNewBtn: 'Approve & add device',
    recheckBtn: 'Resolved, check again',
    outcomeBlockedTitle: 'Cannot approve right now',
    outcomeNewTitle: (name) => `Approving adds a new device "${name}"`,
    outcomeRenamedNote: (requested, assigned) =>
      `"${requested}" is already used by another device, so this one will be named "${assigned}". If it is the same machine, refuse and run whale login --replace.`,
    outcomeNewSafe: 'Existing devices and services are not affected.',
    outcomeFillTitle: (name) => `Approving attaches this machine to "${name}"`,
    outcomeFillDesc: 'This slot is currently vacant because its previous key was revoked or signed out.',
    outcomeTakeoverTitle: (name) => `Approving replaces your existing device "${name}"`,
    outcomeTakeoverOnline: 'The previous machine is currently online. It will disconnect immediately and its key will be revoked.',
    outcomeTakeoverOffline: 'The previous machine’s key will stop working immediately.',
    outcomeServicesLead: (count) => `It will inherit these ${count} service(s) and their existing addresses:`,
    outcomeServicesAria: 'Services to inherit',
    outcomeServicesNote: 'Anyone holding those addresses will connect to this machine instead.',
    outcomeNoServices: 'There are no services attached to this slot.',
  },
}
