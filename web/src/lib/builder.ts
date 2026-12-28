// Pure command builder for exposing and connecting services via whale CLI.
// Keeps protocol/mode rules and --allow-lan detection consistent everywhere.
import type { Mode } from './types.ts'

export type PresetId = 'ssh' | 'web' | 'api' | 'db' | 'orca' | 'nas' | 'rdp' | 'udp'

export interface Preset {
  id: PresetId
  proto: 'tcp' | 'http' | 'ws' | 'udp'
  template: string
  defaultName: string
  defaultTarget: string
  defaultMode: Mode
  allowedModes: readonly Mode[]
  allowLanDefault?: boolean
}

export const PRESETS: readonly Preset[] = [
  { id: 'ssh', proto: 'tcp', template: 'ssh', defaultName: 'ssh', defaultTarget: '22', defaultMode: 'private', allowedModes: ['private'] },
  { id: 'web', proto: 'http', template: 'web', defaultName: 'web', defaultTarget: '3000', defaultMode: 'login', allowedModes: ['private', 'login', 'public'] },
  { id: 'api', proto: 'http', template: 'api', defaultName: 'api', defaultTarget: '8080', defaultMode: 'private', allowedModes: ['private', 'login', 'public'] },
  { id: 'db', proto: 'tcp', template: 'tcp', defaultName: 'db', defaultTarget: '5432', defaultMode: 'private', allowedModes: ['private'] },
  { id: 'orca', proto: 'ws', template: 'orca', defaultName: 'orca', defaultTarget: '', defaultMode: 'link', allowedModes: ['private', 'link'] },
  { id: 'nas', proto: 'http', template: 'nas', defaultName: 'nas', defaultTarget: '192.168.1.20:5000', defaultMode: 'login', allowedModes: ['private', 'login', 'public'], allowLanDefault: true },
  { id: 'rdp', proto: 'tcp', template: 'rdp', defaultName: 'rdp', defaultTarget: '3389', defaultMode: 'private', allowedModes: ['private'] },
  { id: 'udp', proto: 'udp', template: 'udp', defaultName: 'game', defaultTarget: '27015', defaultMode: 'private', allowedModes: ['private'] },
]

export const presetOf = (id: PresetId): Preset => PRESETS.find((p) => p.id === id) ?? PRESETS[0]!

/** Normalizes a service name to a safe whale identifier (lowercase letters, digits, hyphens). */
export function cleanServiceName(raw: string, fallback: string): string {
  const s = raw
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9-]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 32)
  return /^[a-z][a-z0-9-]*$/.test(s) ? s : fallback
}

/** True when a target points to a non-loopback host (e.g. 192.168.1.20:5000). */
export function needsAllowLan(target: string): boolean {
  const t = target.trim()
  if (!t || /^\d{1,5}$/.test(t)) return false
  const host = t.startsWith('[') ? t.slice(1, t.indexOf(']')) : t.split(':')[0] ?? ''
  return host !== '' && host !== '127.0.0.1' && host !== 'localhost' && host !== '::1'
}

/** Sanitizes target port or host:port into a safe single shell token. */
export function cleanTarget(raw: string, fallback: string): string {
  const t = raw.trim().replace(/\s+/g, '')
  if (/^[0-9a-zA-Z.:[\]-]{1,64}$/.test(t)) return t
  return fallback
}

export interface BuiltCommand {
  host: string
  client: string
  needsLan: boolean
  mode: Mode
  usesBrowser: boolean
}

/** Builds ready-to-run host and visitor commands for a service configuration. */
export function buildServiceCommand(opts: {
  presetId: PresetId
  name?: string
  target?: string
  mode?: Mode
  deviceName?: string
  webAvailable?: boolean
}): BuiltCommand {
  const p = presetOf(opts.presetId)
  const name = cleanServiceName(opts.name ?? '', p.defaultName)
  const target = p.id === 'orca' ? '' : cleanTarget(opts.target ?? '', p.defaultTarget)
  let mode: Mode = opts.mode && p.allowedModes.includes(opts.mode) ? opts.mode : p.defaultMode
  if (opts.webAvailable === false && (mode === 'login' || mode === 'public')) mode = 'private'
  const needsLan = target !== '' && needsAllowLan(target)

  const parts: string[] = ['whale', 'service', 'add', p.template]
  const omitTarget =
    p.id === 'orca' ||
    (p.id === 'ssh' && target === '22') ||
    (p.id === 'rdp' && target === '3389')
  if (target && !omitTarget) parts.push(target)
  if (name !== p.template) parts.push('--name', name)
  if (p.id === 'web' && mode !== 'login') parts.push('--mode', mode)
  else if (p.id === 'nas' && mode !== 'login') parts.push('--mode', mode)
  else if (p.id === 'orca' && mode !== 'link') parts.push('--mode', mode)
  else if (p.id !== 'web' && p.id !== 'nas' && p.id !== 'orca' && mode !== 'private') parts.push('--mode', mode)
  if (needsLan) parts.push('--allow-lan')

  const dev = opts.deviceName && /^[\p{L}\p{N}][\p{L}\p{N}._-]*$/u.test(opts.deviceName) ? opts.deviceName : 'mini'
  const svcRef = `${dev}/${name}`

  let client: string
  let usesBrowser = false
  if (p.id === 'orca' && mode === 'link') {
    client = 'whale pair'
  } else if (mode === 'login' || mode === 'public') {
    client = `https://${name}-<random>.t.whalebridge.dev`
    usesBrowser = true
  } else if (mode === 'link') {
    client = `wss://<hub>/t/<secret>`
    usesBrowser = true
  } else if (p.id === 'ssh') {
    client = `ssh -o ProxyCommand='whale connect ${svcRef} --stdio' user@${dev}`
  } else if (p.proto === 'http') {
    client = `whale connect ${svcRef} --listen 127.0.0.1:18080`
  } else if (p.proto === 'udp') {
    client = `whale connect ${svcRef} --listen 127.0.0.1:${/^\d+$/.test(target) ? target : '27015'}`
  } else {
    const port = /^\d+$/.test(target) ? target : target.includes(':') ? target.split(':').pop() ?? '15432' : '15432'
    const listenPort = Number(port) > 0 && Number(port) < 1024 ? String(10000 + Number(port)) : port
    client = `whale connect ${svcRef} --listen 127.0.0.1:${listenPort}`
  }

  return { host: parts.join(' '), client, needsLan, mode, usesBrowser }
}
