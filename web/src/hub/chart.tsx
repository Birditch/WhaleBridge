'use client'
// Traffic as columns: what came from the device below, what went to it on top. The numbers of one column
// stand above the chart, and the arrow keys go through them; the same numbers are in a table beside it.
import { useEffect, useRef, useState, type KeyboardEvent, type PointerEvent, type ReactNode } from 'react'
import { INSIGHT_MESSAGES } from '@/i18n/insight'
import { useMessages } from '@/i18n/use-i18n'
import { now } from '@/lib/api'
import { num, size } from '@/lib/format'
import { directly, marks, partly, relayed, scale, stretchName, unfinished, unkept } from '@/lib/traffic'
import type { Moved, Traffic } from '@/lib/types'

export type Way = 'relay' | 'direct'

const WAYS = {
  relay: { all: relayed, to: (m: Moved) => m.up, from: (m: Moved) => m.down },
  direct: { all: directly, to: (m: Moved) => m.directUp, from: (m: Moved) => m.directDown },
}

/** The room for the numbers of the axis, above the columns, and for the times under them. */
const LEFT = 62
const TOP = 10
const UNDER = 24

/** A column with its upper corners rounded. */
const capped = (x: number, y: number, w: number, h: number): string => {
  const r = Math.min(4, w / 2, h)
  return `M${x} ${y + h}V${y + r}Q${x} ${y} ${x + r} ${y}H${x + w - r}Q${x + w} ${y} ${x + w} ${y + r}V${y + h}Z`
}

export function Chart({ data, way, picked, pick, children }: {
  data: Traffic
  way: Way
  /** The number of the column whose numbers are shown. */
  picked: number
  pick: (i: number) => void
  /** Stands beside the numbers of the column. */
  children?: ReactNode
}) {
  const { locale, t } = useMessages(INSIGHT_MESSAGES)
  const box = useRef<HTMLDivElement>(null)
  const [width, setWidth] = useState(0)
  useEffect(() => {
    const el = box.current
    if (!el) return
    const watch = new ResizeObserver(([e]) => setWidth(Math.floor(e!.contentRect.width)))
    watch.observe(el)
    return () => watch.disconnect()
  }, [])

  const { series, span } = data
  const of = WAYS[way]
  const height = way === 'relay' ? 180 : 96
  const wide = Math.max(0, width - LEFT)
  const each = wide / series.length
  const bar = Math.max(2, Math.min(24, each * 0.7))
  const { top, ticks } = scale(Math.max(0, ...series.map(of.all)))
  const y = (v: number) => TOP + height - (v / top) * height
  const dark = unkept(data) * each

  const p = series[picked]!
  const name = stretchName(p.at, span) + (partly(p.at, data) ? ` · ${t.partly}` : '') + (unfinished(p.at, span, now()) ? ` · ${t.going}` : '')
  const kept = picked >= unkept(data)
  const parts = [
    [t.toDevice, t.onTop, size(of.to(p)), 'to'],
    [t.fromDevice, t.below, size(of.from(p)), 'from'],
  ] as const
  const streams = way === 'relay' && t.streamCount(num(p.streams, locale), p.streams === 1)

  const move = (e: KeyboardEvent) => {
    const to = { ArrowLeft: picked - 1, ArrowDown: picked - 1, ArrowRight: picked + 1, ArrowUp: picked + 1, Home: 0, End: series.length - 1 }[e.key]
    if (to === undefined) return
    e.preventDefault()
    pick(Math.min(series.length - 1, Math.max(0, to)))
  }
  const point = (e: PointerEvent) => {
    const x = e.clientX - box.current!.getBoundingClientRect().left - LEFT
    if (x >= 0 && each > 0) pick(Math.min(series.length - 1, Math.floor(x / each)))
  }

  return (
    <div className="chart">
      <div className="readout">
        <div>
          <b>{name}</b>
          {kept ? (
            <>
              {parts.map(([k, where, v, cls]) => (
                <span key={cls}>
                  <i className={'swatch ' + cls} aria-hidden="true" />
                  {k}
                  <small>{where}</small> <b>{v}</b>
                </span>
              ))}
              {streams && <span>{streams}</span>}
            </>
          ) : (
            <span>{t.notKept}</span>
          )}
        </div>
        {children}
      </div>
      <div
        ref={box}
        className={'plot ' + way}
        role="slider"
        tabIndex={0}
        aria-label={t.chartAria(way === 'relay' ? t.relayedChart : t.directChart)}
        aria-valuemin={0}
        aria-valuemax={series.length - 1}
        aria-valuenow={picked}
        aria-valuetext={[name, ...(kept ? [...parts.map(([k, , v]) => `${k} ${v}`), streams] : [t.notKept])].filter(Boolean).join(', ')}
        onKeyDown={move}
        onPointerMove={(e) => e.pointerType === 'mouse' && point(e)}
        onPointerDown={point}
      >
        {width > 0 && (
          <svg width={width} height={TOP + height + UNDER} aria-hidden="true">
            {dark > 0 && (
              <>
                <rect className="dark" x={LEFT} y={TOP} width={dark} height={height} />
                {dark > 90 && (
                  <text x={LEFT + dark / 2} y={TOP + height / 2} textAnchor="middle">
                    {t.notKept}
                  </text>
                )}
              </>
            )}
            <rect className="picked" x={LEFT + picked * each} y={TOP} width={each} height={height} />
            {ticks.map((k) => (
              <g key={k.at}>
                <line x1={LEFT} x2={width} y1={Math.round(y(k.at)) + 0.5} y2={Math.round(y(k.at)) + 0.5} />
                <text x={LEFT - 8} y={y(k.at) + 4} textAnchor="end">
                  {k.label}
                </text>
              </g>
            ))}
            {series.map((s, i) => {
              if (!of.all(s)) return null
              const x = LEFT + i * each + (each - bar) / 2
              // However little it was, it can be seen that something moved.
              const from = of.from(s) && Math.max(1, (of.from(s) / top) * height)
              const to = of.to(s) && Math.max(1, (of.to(s) / top) * height)
              const gap = from > 3 && to > 3 ? 2 : 0
              const base = TOP + height
              return (
                <g key={s.at}>
                  {from > 0 && (to > 0 ? <rect className="from" x={x} y={base - from} width={bar} height={from} /> : <path className="from" d={capped(x, base - from, bar, from)} />)}
                  {to > 0 && <path className="to" d={capped(x, base - from - to, bar, to - gap)} />}
                </g>
              )
            })}
            {marks(series, span, wide).map((m) => {
              const x = LEFT + (m.i + 0.5) * each
              const end = x > width - 18
              return (
                <text key={m.i} x={end ? width : x} y={TOP + height + 17} textAnchor={end ? 'end' : 'middle'}>
                  {m.label}
                </text>
              )
            })}
          </svg>
        )}
      </div>
    </div>
  )
}
