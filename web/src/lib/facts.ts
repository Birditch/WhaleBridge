// What a computer says of itself, in the words of `whale facts`, and what of it is different from before.
import { DEFAULT_LOCALE, type Locale } from './locale.ts'
import type { Facts } from './types.ts'

const SYSTEMS: Record<string, string> = { darwin: 'macOS', linux: 'Linux', windows: 'Windows' }

const WORDS = {
  zh: {
    system: '系统',
    kernel: '内核',
    cpu: '处理器',
    memory: '内存',
    virtual: '虚拟环境',
    zone: '时区',
    locale: '语言',
    version: '鲸桥版本',
    package: '安装方式',
    scope: '服务归谁',
    manager: '服务由谁管',
    direct: '直连',
    update: '自动更新',
    unknown: '看不出来',
    cpus: (n: number) => `，${n} 个`,
    offset: (v: string) => `（UTC${v}）`,
    nameless: '看不出名字',
    values: {
      virtual: { none: '没有发现虚拟机或容器', container: '在容器里', vm: '在虚拟机里', wsl: '在 WSL 里' },
      package: { homebrew: 'Homebrew', scoop: 'Scoop', deb: 'deb 包', rpm: 'rpm 包', msi: 'MSI 安装包', script: '安装脚本', file: '直接放在那里的程序文件' },
      scope: { user: '登录用户自己的后台服务', system: '系统级的后台服务' },
      manager: { windows: 'Windows 服务管理器', none: '没有，自己运行 whale daemon' },
      switch: { on: '允许', off: '已关闭' },
      update: { on: '开着', off: '没有开' },
    },
  },
  en: {
    system: 'System',
    kernel: 'Kernel',
    cpu: 'Processor',
    memory: 'Memory',
    virtual: 'Virtual machine',
    zone: 'Time zone',
    locale: 'Language',
    version: 'WhaleBridge version',
    package: 'Installed with',
    scope: 'Service belongs to',
    manager: 'Service is run by',
    direct: 'Direct connections',
    update: 'Automatic updates',
    unknown: 'Could not tell',
    cpus: (n: number) => `, ${n} ${n === 1 ? 'core' : 'cores'}`,
    offset: (v: string) => ` (UTC${v})`,
    nameless: 'Name unknown',
    values: {
      virtual: { none: 'No virtual machine or container found', container: 'In a container', vm: 'In a virtual machine', wsl: 'In WSL' },
      package: { homebrew: 'Homebrew', scoop: 'Scoop', deb: 'deb package', rpm: 'rpm package', msi: 'MSI installer', script: 'Install script', file: 'A program file placed by hand' },
      scope: { user: 'The signed-in user', system: 'The system' },
      manager: { windows: 'Windows service manager', none: 'Nothing, whale daemon was started by hand' },
      switch: { on: 'Allowed', off: 'Turned off' },
      update: { on: 'On', off: 'Off' },
    },
  },
}

const word = (words: Record<string, string>, v: string): string => (Object.hasOwn(words, v) ? words[v]! : v)

/** The name of a language and its country, from what a system calls them: zh_CN.UTF-8. */
function language(v: string, locale: Locale): string {
  const tag = v.split(/[.@]/)[0]!.replaceAll('_', '-')
  try {
    return new Intl.DisplayNames(locale, { type: 'language', fallback: 'none' }).of(tag) ?? v
  } catch {
    return v // C, POSIX and whatever else is no language.
  }
}

/** The lines of what a computer said. An empty value is one it could not tell. */
function lines(f: Facts, locale: Locale) {
  const w = WORDS[locale]
  const system = word(SYSTEMS, f.system)
  return {
    system: f.release || system,
    version: f.version,
    kernel: f.kernel,
    cpu: f.arch && f.arch + (f.cpus > 0 ? w.cpus(f.cpus) : ''),
    memory: f.memoryGiB > 0 ? f.memoryGiB + ' GiB' : '',
    virtual: word(w.values.virtual, f.virtual),
    // Either may be missing. An offset alone must not pass for the name of a zone, least of all +00:00 for UTC.
    zone: f.offset ? (f.zone || w.nameless) + w.offset(f.offset) : f.zone,
    locale: language(f.locale, locale),
    package: word(w.values.package, f.package),
    scope: word(w.values.scope, f.scope),
    manager: word(w.values.manager, f.manager),
    direct: word(w.values.switch, f.direct),
    update: word(w.values.update, f.update),
  }
}

export interface FactLine {
  key: string
  label: string
  value: string
  /** What it was at the first sign-in, when that is something else. */
  was?: string
}

/** A zone is another one by its name. Its offset also changes with the season, and only counts where there was no name. */
const moved = (now: Facts, first: Facts) => (first.zone ? first.zone !== now.zone : first.offset !== now.offset)

export function factLines(now: Facts, first: Facts | null, locale: Locale = DEFAULT_LOCALE): FactLine[] {
  const w = WORDS[locale]
  const is = lines(now, locale)
  const was = first && lines(first, locale)
  return (Object.keys(is) as (keyof typeof is)[]).map((key) => ({
    key,
    label: w[key],
    value: is[key] || w.unknown,
    // What could not be told then and can be now is no change of the computer.
    ...(was && was[key] && (key === 'zone' ? moved(now, first) : was[key] !== is[key]) ? { was: was[key] } : {}),
  }))
}
