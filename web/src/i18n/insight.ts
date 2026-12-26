// What both consoles say about traffic, computers, events and sign-ins. Loaded by /app and /admin.
import type { Locale } from '@/lib/locale'

export interface InsightMessages {
  traffic: string
  rangeAria: string
  lastDay: string
  lastMonth: string
  subDay: string
  subMonth: string
  subOneDay: (day: string) => string
  dayBefore: string
  dayAfter: string
  only: (what: string) => string
  onlyAccount: string
  onlyDevice: string
  onlyService: string
  showAll: (what: string) => string
  relayed: string
  streams: string
  direct: string
  directNote: string
  toDevice: string
  fromDevice: string
  onTop: string
  below: string
  relayedChart: string
  directChart: string
  directChartNote: string
  chartAria: (what: string) => string
  streamCount: (n: string, one: boolean) => string
  going: string
  partly: string
  byHour: string
  notKept: string
  notKeptNote: (since: string) => string
  nothing: string
  numbers: (span: 'hour' | 'day') => string
  colWhen: string
  colDay: string
  byAccount: string
  byDevice: string
  byService: string
  colAccount: string
  colDevice: string
  colService: string
  narrow: string
  narrowAria: (name: string) => string
  removed: string
  ofRelay: string
  topOnly: (n: number) => string
  topMore: string
  glance: (span: 'hour' | 'day') => string
  glanceDirect: (size: string) => string
  glanceMore: string
  machine: string
  machineLead: string
  machineSaid: (at: string) => string
  machineNone: string
  firstWas: (was: string) => string
  enrolled: string
  called: string
  linked: string
  from: (origin: string) => string
  events: string
  eventsLead: string
  eventsNone: string
  colWhat: string
  colDetail: string
  colOrigin: string
  asRecorded: (words: string) => string
  colTime: string
  showRest: (all: string) => string
  loadMost: string
  ranOut: string
  ranOutLead: string
  removedTitle: string
  removedNamed: (name: string) => string
  removedBody: string
  person: string
  firstLogin: string
  latestLogin: string
  loginCount: string
  times: (n: string, one: boolean) => string
  noLogins: string
  githubSince: string
  githubEmail: string
  githubEmailNote: string
  githubPage: string
  noGithub: string
}

export const INSIGHT_MESSAGES: Record<Locale, InsightMessages> = {
  zh: {
    traffic: '流量',
    rangeAria: '看多长时间',
    lastDay: '最近 24 小时',
    lastMonth: '最近 30 天',
    subDay: '每小时一格，时间是你这里的。',
    subMonth: '每天一格，按 UTC 分日，和每月的额度算法一样。',
    subOneDay: (day) => `${day} 这一天（按 UTC 分日），每小时一格，时间是你这里的。`,
    dayBefore: '前一天',
    dayAfter: '后一天',
    only: (what) => `只看${what}`,
    onlyAccount: '账号',
    onlyDevice: '设备',
    onlyService: '服务',
    showAll: (what) => `不再只看${what}`,
    relayed: '经过中继',
    streams: '连接',
    direct: '直连',
    directNote: '两台电脑之间直接传的，不占额度。由设备报上来，会晚一些。',
    toDevice: '发往设备',
    fromDevice: '来自设备',
    onTop: '在上',
    below: '在下',
    relayedChart: '经过中继的流量',
    directChart: '直连的流量',
    directChartNote: '两台电脑之间直接传的，不经过中继，也不占额度。每台设备大约每 15 分钟报一次，所以会算在报上来的那个小时里。',
    chartAria: (what) => `${what}，按左右方向键一格一格地看`,
    streamCount: (n) => `${n} 次连接`,
    going: '还没结束',
    partly: '只记了后面一段',
    byHour: '按小时看这一天',
    notKept: '没有记录',
    notKeptNote: (since) => `从 ${since} 开始才有记录。以前的不知道，不等于没有流量。`,
    nothing: '这段时间没有流量。',
    numbers: (span) => (span === 'day' ? '每天的数字' : '每小时的数字'),
    colWhen: '时间',
    colDay: '日期（UTC）',
    byAccount: '按账号',
    byDevice: '按设备',
    byService: '按服务',
    colAccount: '账号',
    colDevice: '设备',
    colService: '服务',
    narrow: '只看这个',
    narrowAria: (name) => `只看 ${name} 的流量`,
    removed: '已移除',
    ofRelay: '写在中继的配置里，不属于任何账号',
    topOnly: (n) => `这里只列了最多的 ${n} 个。`,
    topMore: '列出最多的 100 个',
    glance: (span) => (span === 'day' ? '最近 30 天的流量' : '最近 24 小时的流量'),
    glanceDirect: (size) => `图里只有经过中继的。另有 ${size} 是两台电脑之间直接传的，不占额度。`,
    glanceMore: '看详细流量',
    machine: '这台电脑的情况',
    machineLead: '登录时发来一次，以后有变化时再发。在那台电脑上运行 whale facts，看到的是同一份。',
    machineSaid: (at) => `下面是 ${at} 发来的。`,
    machineNone: '这台电脑还没有发来自己的情况。可能是鲸桥的版本太旧，更新之后就会有。',
    firstWas: (was) => `第一次登录时是 ${was}`,
    enrolled: '最近一次登录',
    called: '最近一次联系门户',
    linked: '最近一次连上中继',
    from: (origin) => `来自 ${origin}`,
    events: '发生过什么',
    eventsLead: '什么时候上线、下线，为什么，换过什么。保留 90 天。',
    eventsNone: '最近 90 天没有记录。',
    colWhat: '事情',
    colDetail: '说明',
    colOrigin: '来源 IP',
    asRecorded: (words) => `记录里的原话：${words}`,
    colTime: '时间',
    showRest: (all) => `显示全部 ${all} 条`,
    loadMost: '加载最近 500 条',
    ranOut: '流量用完和恢复',
    ranOutLead: '额度用完之后，所有服务停止转发，直到下个月，或者额度变多了。保留 90 天。',
    removedTitle: '这台设备已经移除',
    removedNamed: (name) => `${name}（已移除）`,
    removedBody: '它的服务和地址都已经作废。下面是它留下的记录。',
    person: '登录网页的记录',
    firstLogin: '第一次登录',
    latestLogin: '最近一次登录',
    loginCount: '一共登录过',
    times: (n) => `${n} 次`,
    noLogins: '还没有记录。下次用 GitHub 登录网页之后就会有。',
    githubSince: 'GitHub 账号注册于',
    githubEmail: '公开的邮箱',
    githubEmailNote: '写在 GitHub 主页上、谁都看得到的那个',
    githubPage: 'GitHub 主页',
    noGithub: '没有公开',
  },
  en: {
    traffic: 'Traffic',
    rangeAria: 'Time range',
    lastDay: 'Last 24 hours',
    lastMonth: 'Last 30 days',
    subDay: 'One column an hour, in your local time.',
    subMonth: 'One column a day. Days are counted in UTC, the same way as the monthly allowance.',
    subOneDay: (day) => `${day}, counted in UTC. One column an hour, in your local time.`,
    dayBefore: 'Day before',
    dayAfter: 'Day after',
    only: (what) => `Only ${what}`,
    onlyAccount: 'account',
    onlyDevice: 'device',
    onlyService: 'service',
    showAll: (what) => `Stop showing only this ${what}`,
    relayed: 'Through the relay',
    streams: 'Connections',
    direct: 'Direct',
    directNote: 'Sent straight between two computers and not counted against the allowance. Devices report it, a little late.',
    toDevice: 'To device',
    fromDevice: 'From device',
    onTop: 'top',
    below: 'bottom',
    relayedChart: 'Traffic through the relay',
    directChart: 'Direct traffic',
    directChartNote:
      'Sent straight between two computers, without the relay and not counted against the allowance. Each device reports about every 15 minutes, so it is booked in the hour the report arrived.',
    chartAria: (what) => `${what}. Use the left and right arrow keys to go through the columns`,
    streamCount: (n, one) => `${n} ${one ? 'connection' : 'connections'}`,
    going: 'not over yet',
    partly: 'only the last part was recorded',
    byHour: 'See this day by the hour',
    notKept: 'Not recorded',
    notKeptNote: (since) => `Records begin on ${since}. What came before is not known, which does not mean there was no traffic.`,
    nothing: 'There was no traffic in this time.',
    numbers: (span) => (span === 'day' ? 'Numbers for each day' : 'Numbers for each hour'),
    colWhen: 'Time',
    colDay: 'Date (UTC)',
    byAccount: 'By account',
    byDevice: 'By device',
    byService: 'By service',
    colAccount: 'Account',
    colDevice: 'Device',
    colService: 'Service',
    narrow: 'Show only this',
    narrowAria: (name) => `Show only the traffic of ${name}`,
    removed: 'Removed',
    ofRelay: 'Set in the configuration of the relay, belongs to no account',
    topOnly: (n) => `Only the top ${n} are listed.`,
    topMore: 'List the top 100',
    glance: (span) => (span === 'day' ? 'Traffic in the last 30 days' : 'Traffic in the last 24 hours'),
    glanceDirect: (size) => `This is only what went through the relay. Another ${size} went straight between two computers, which does not count against the allowance.`,
    glanceMore: 'See traffic in detail',
    machine: 'About this computer',
    machineLead: 'Sent once when it signs in, and again when something changes. Run whale facts on that computer to see the same list.',
    machineSaid: (at) => `This is what it sent on ${at}.`,
    machineNone: 'This computer has not said anything about itself yet. Its WhaleBridge may be too old; it will after an update.',
    firstWas: (was) => `${was} at the first sign-in`,
    enrolled: 'Last sign-in',
    called: 'Last contact with the hub',
    linked: 'Last connected to the relay',
    from: (origin) => `from ${origin}`,
    events: 'What happened',
    eventsLead: 'When it came online and went offline, why, and what changed. Kept for 90 days.',
    eventsNone: 'Nothing on record in the last 90 days.',
    colWhat: 'Event',
    colDetail: 'Details',
    colOrigin: 'Source IP',
    asRecorded: (words) => `As recorded: ${words}`,
    colTime: 'Time',
    showRest: (all) => `Show all ${all}`,
    loadMost: 'Load the latest 500',
    ranOut: 'When traffic ran out',
    ranOutLead: 'Once the allowance is used up, all services stop forwarding until the next month, or until there is more of it. Kept for 90 days.',
    removedTitle: 'This device has been removed',
    removedNamed: (name) => `${name} (removed)`,
    removedBody: 'Its services and addresses no longer work. Below is what is left on record.',
    person: 'Sign-ins on the web',
    firstLogin: 'First sign-in',
    latestLogin: 'Latest sign-in',
    loginCount: 'Sign-ins in all',
    times: (n, one) => `${n} ${one ? 'time' : 'times'}`,
    noLogins: 'Nothing on record yet. There will be after the next sign-in with GitHub.',
    githubSince: 'On GitHub since',
    githubEmail: 'Public email',
    githubEmailNote: 'The one on the GitHub profile, which anyone can see',
    githubPage: 'GitHub profile',
    noGithub: 'Not public',
  },
}
