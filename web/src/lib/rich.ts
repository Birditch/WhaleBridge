// The little markup the guide is written in: `code`, **bold** and [a link](/somewhere).
// It is cut into pieces here and made into elements where it is shown, so that no text
// is ever handed to the browser as markup.

export interface Piece {
  kind: 'text' | 'code' | 'bold' | 'link'
  text: string
  /** Where a link leads: a path of this hub, or the source code. */
  href?: string
}

const MARK = /`([^`]+)`|\*\*([^*]+)\*\*|\[([^\]]+)\]\(([^)\s]+)\)/g
/** A page of this hub, or a place in the repository of the source code. */
const LEADS = /^(?:\/(?!\/)[\w./#?=&%-]*|https:\/\/github\.com\/Birditch\/WhaleBridge(?:[/#?][\w./#?=&%-]*)?)$/

export function pieces(text: string): Piece[] {
  const out: Piece[] = []
  let at = 0
  const plain = (to: number) => {
    if (to > at) out.push({ kind: 'text', text: text.slice(at, to) })
  }
  for (const m of text.matchAll(MARK)) {
    const [whole, code, bold, label, href] = m
    if (label !== undefined && !LEADS.test(href ?? '')) continue // not a link this page may make: left as it is written
    plain(m.index)
    if (code !== undefined) out.push({ kind: 'code', text: code })
    else if (bold !== undefined) out.push({ kind: 'bold', text: bold })
    else out.push({ kind: 'link', text: label ?? '', href })
    at = m.index + whole.length
  }
  plain(text.length)
  return out
}

/** Whether a link leaves this hub, and so opens beside it. */
export const leaves = (href: string): boolean => !href.startsWith('/')
