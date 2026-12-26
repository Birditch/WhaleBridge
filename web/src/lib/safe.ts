// Names and addresses are chosen by other people. These decide what one may
// be used for; everything else about it is shown as plain text.
import type { Service } from './types.ts'

/** The address when a browser can open it, otherwise nothing: only http and https ever become a link. */
export const web = (address: string | null | undefined): string | null =>
  /^https?:\/\//.test(address || '') ? (address as string) : null

/** A single safe shell/config identifier token, falling back to fallback when unsafe. */
export const safeToken = (name: string, fallback: string): string =>
  /^[\p{L}\p{N}][\p{L}\p{N}._-]*$/u.test(name) ? name : fallback

/**
 * How a command names a service. A device may be called anything, so its name
 * goes into a command only when a shell reads it as one plain word. The id
 * always works.
 */
export const ref = (s: Pick<Service, 'id' | 'name' | 'device'>): string =>
  /^[\p{L}\p{N}][\p{L}\p{N}._-]*$/u.test(s.device.name) ? s.device.name + '/' + s.name : s.id

/** An address that is a password, without the part that makes it one. */
export const masked = (address: string): string => address.replace(/[^/]+$/, '••••••••••••')

/** Avatars come from GitHub or not at all. */
export const face = (avatar: string | null | undefined): string | null =>
  String(avatar || '').startsWith('https://avatars.githubusercontent.com/') ? (avatar as string) : null

/** The page of somebody on GitHub, or nothing. */
export const profile = (address: string | null | undefined): string | null =>
  String(address || '').startsWith('https://github.com/') ? (address as string) : null
