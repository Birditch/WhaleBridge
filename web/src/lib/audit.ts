// What a record of the audit log is about. The subject is a few words, whose meaning depends on the action.

export type About =
  /** An account by its number. bytes is the size of a traffic pack; devices is extra device slots. */
  | { what: 'account'; id: number; bytes?: number; devices?: number }
  | { what: 'device'; id: string }
  | { what: 'service'; id: string }
  | { what: 'text'; text: string }

export function aboutOf(action: string, subject: string): About {
  const [first = '', more] = subject.split(' ')
  if (/^(user|admin)\./.test(action) && /^\d+$/.test(first))
    return {
      what: 'account',
      id: Number(first),
      ...(action === 'user.pack' && Number(more) > 0 ? { bytes: Number(more) } : {}),
      ...(action === 'user.device_pack' && Number(more) > 0 ? { devices: Number(more) } : {}),
    }
  if (/^device\./.test(action) && first) return { what: 'device', id: subject }
  if (/^service\./.test(action) && first) return { what: 'service', id: subject }
  return { what: 'text', text: subject }
}
