'use client'
// Reusable UI primitives shared across the account and operator consoles.
import { useState, type ReactNode } from 'react'
import { useSharedI18n } from '@/i18n/use-i18n'
import { onServer } from '@/lib/api'
import { toCsv } from '@/lib/csv'
import { time } from '@/lib/format'
import type { Tone } from '@/lib/meaning'
import { CopyCommand } from '@/parts/command'
import { DownloadIcon } from '@/parts/icons'
import { copy, hasData, load, poll, toast, useHub, useSlot } from './store'

export const On = ({ tone, children }: { tone: Tone; children: ReactNode }) => (
  <span className="on" data-s={tone}>
    {children}
  </span>
)

export function Command({ text, label, focus }: { text: string; label?: string; focus?: boolean }) {
  const { t } = useSharedI18n()
  const what = label ?? t.common.commandLabel
  return (
    <CopyCommand
      text={text}
      label={what}
      focus={focus}
      onCopied={(ok, _txt, pre) => {
        toast(ok ? t.common.copiedNamed(what) : pre ? t.common.copyManualSelected : t.common.copyManualOpenService)
      }}
    />
  )
}

/** Copies a structured table as formula-safe CSV straight to clipboard. */
export function CsvCopy({
  headers,
  rows,
  className = 'sm',
}: {
  headers: readonly string[]
  rows: readonly (readonly (string | number | null | undefined)[])[]
  className?: string
}) {
  const { t } = useSharedI18n()
  if (!rows.length) return null
  return (
    <button
      type="button"
      className={className}
      onClick={() => void copy(toCsv(headers, rows), t.common.csvCopied)}
    >
      <DownloadIcon className="icon-xs" />
      <span>{t.common.copyCsv}</span>
    </button>
  )
}

/** A button that cannot be pressed again while what it does is under way. */
export function Act({ run, disabled, ...rest }: { run: () => Promise<void> } & React.ComponentProps<'button'>) {
  const [busy, setBusy] = useState(false)
  return (
    <button
      type="button"
      {...rest}
      disabled={busy || disabled}
      onClick={async () => {
        setBusy(true)
        try {
          await run()
        } finally {
          setBusy(false)
        }
      }}
    />
  )
}

export const Back = ({ href, children }: { href: string; children: ReactNode }) => (
  <a className="back" href={href}>
    ← {children}
  </a>
)

export const Title = ({ sub, acts, children }: { sub?: ReactNode; acts?: ReactNode; children: ReactNode }) => (
  <div className="title">
    <div>
      <h1>{children}</h1>
      {sub && <p>{sub}</p>}
    </div>
    {acts && <div className="acts">{acts}</div>}
  </div>
)

/** The pages of one thing, each with an address of its own. */
export const Tabs = ({ label, items }: { label: string; items: { href: string; text: string; current: boolean; count?: number }[] }) => (
  <nav className="tabs" aria-label={label}>
    {items.map((i) => (
      <a key={i.href} href={i.href} aria-current={i.current ? 'page' : undefined}>
        {i.text}
        {i.count !== undefined && <span className="count">{i.count}</span>}
      </a>
    ))}
  </nav>
)

/** A row of figures: what there is, at a glance. */
export const Stats = ({ children }: { children: ReactNode }) => <dl className="card stats">{children}</dl>

export const Stat = ({
  k,
  more,
  tone,
  href,
  children,
}: {
  k: string
  more?: ReactNode
  tone?: Tone
  href?: string
  children: ReactNode
}) => (
  <div data-s={tone} className={href ? 'stat-link' : undefined}>
    <dt>{href ? <a href={href}>{k}</a> : k}</dt>
    <dd>{children}</dd>
    {more && <dd className="more">{more}</dd>}
  </div>
)

export const Fact = ({ k, more, tone, children }: { k: string; more?: ReactNode; tone?: Tone; children: ReactNode }) => (
  <div>
    <dt>{k}</dt>
    <dd data-s={tone}>
      {children}
      {more && <small>{more}</small>}
    </dd>
  </div>
)

export const Blank = ({ title, text, children }: { title: string; text: string; children?: ReactNode }) => (
  <div className="card blank">
    <h2>{title}</h2>
    <p>{text}</p>
    {children}
  </div>
)

export const PendingSkeleton = ({ label }: { label: string }) => (
  <div className="skel-stack" role="status" aria-label={label}>
    <span className="sr">{label}</span>
    <div className="skel-kpis" aria-hidden="true">
      <div className="skel-box skel-kpi" />
      <div className="skel-box skel-kpi" />
      <div className="skel-box skel-kpi" />
      <div className="skel-box skel-kpi" />
    </div>
    <div className="skel-box skel-card" aria-hidden="true" />
  </div>
)

function Retry() {
  const { t } = useSharedI18n()
  return (
    <button type="button" onClick={() => void poll(true)}>
      {t.common.retryNow}
    </button>
  )
}

/** Says that what is shown is not the latest, when one of these could not be read again. */
export function Stale({ paths }: { paths: string[] }) {
  const { t } = useSharedI18n()
  const { slots } = useHub()
  const s = paths.map((p) => slots[p]).find((s) => s?.error && s.data)
  return (
    s && (
      <div className="note warn line" role="status">
        <div>
          <b>{t.frame.staleTitle}</b>
          {t.frame.staleBody(s.error ?? '', time(onServer(s.at)))}
        </div>
        <Retry />
      </div>
    )
  )
}

/** What stands where an answer has not arrived yet. */
export function Pending({ path }: { path: string }) {
  const { t } = useSharedI18n()
  const { error } = useSlot(path)
  return error ? (
    <Blank title={t.frame.pendingErrorTitle} text={error}>
      <Retry />
    </Blank>
  ) : (
    <PendingSkeleton label={t.common.loading} />
  )
}

export interface Row {
  key: string | number
  cells: ReactNode[]
}

/**
 * A table on a wide screen, a list of cards on a narrow one. The roles are
 * written out because display:block takes them away.
 */
export const Table = ({ name, heads, rows, num }: { name: string; heads: string[]; rows: Row[]; num?: number }) => (
  <table className={name} role="table">
    <thead role="rowgroup">
      <tr role="row">
        {heads.map((t) => (
          <th key={t} scope="col" role="columnheader">
            {t}
          </th>
        ))}
      </tr>
    </thead>
    <tbody role="rowgroup">
      {rows.map(({ key, cells: [head, ...cells] }) => (
        <tr key={key} role="row">
          <th scope="row" role="rowheader">
            {head}
          </th>
          {cells.map((c, i) => (
            <td key={i} role="cell" className={i + 1 === num ? 'n' : undefined} data-l={heads[i + 1]}>
              <div>{c}</div>
            </td>
          ))}
        </tr>
      ))}
    </tbody>
  </table>
)

/** The first look at a list that grows, and the most the hub gives of it. */
export const FEW = 100
export const MOST = 500

/** Under a list that has more to it: reads as much of it as the hub gives. path ends in how many. */
export function LoadMore({ path, depth, count, deepen, children }: {
  path: string
  depth: number
  count: number
  deepen: (depth: number) => void
  children: ReactNode
}) {
  const { t } = useSharedI18n()
  if (depth >= MOST || count < depth) return null
  return (
    <div className="pad">
      <Act
        run={async () => {
          await load(path + MOST)
          if (hasData(path + MOST)) deepen(MOST)
          else toast(t.common.loadMoreFailed)
        }}
      >
        {children}
      </Act>
    </div>
  )
}

export const Points = ({ of }: { of: ReactNode[] }) => (
  <ul>
    {of.map((x, i) => (
      <li key={i}>{x}</li>
    ))}
  </ul>
)

export const Field = ({ label, note, value = '' }: { label: string; note: string; value?: string }) => (
  <label className="f">
    {label}
    <small>{note}</small>
    <input name="name" defaultValue={value} autoComplete="off" maxLength={96} />
  </label>
)

export const typed = (f: FormData): string => String(f.get('name') ?? '')
