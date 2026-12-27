"use client"

import { useId, useRef, useState } from "react"

import { cn } from "@/lib/utils"

/** 820 ms below a second, 1.7 s above it. */
export function fmtMs(ms: number) {
  return ms < 1000 ? `${Math.round(ms)} ms` : `${(ms / 1000).toFixed(ms < 10_000 ? 1 : 0)} s`
}

export function fmtUsd(v: number) {
  return `$${v.toFixed(v === 0 ? 0 : v < 0.1 ? 3 : 2)}`
}

export function fmtDay(date: string, long = false) {
  return new Date(`${date}T00:00:00Z`).toLocaleDateString(undefined, { month: "short", day: "numeric", ...(long && { weekday: "short" }), timeZone: "UTC" })
}

const W = 640
const H = 168
const LEFT = 40 // room for the value labels on the left
const TOP = 8
const PLOT_W = W - LEFT
const PLOT_H = H - TOP

/** A round-ish top for the y axis, so the labels read 0 / 5 / 10 and not 0 / 4.7 / 9.4. */
function niceMax(v: number) {
  if (v <= 0) return 1
  const pow = 10 ** Math.floor(Math.log10(v))
  const n = v / pow
  return (n <= 1 ? 1 : n <= 2 ? 2 : n <= 5 ? 5 : 10) * pow
}

type Row = { label: string; color: string; value: string }

/** Hover card shared by the charts: it follows the hovered day and stays inside the chart. */
function Tip({ at, title, rows }: { at: number; title: string; rows: Row[] }) {
  const edge = at < 0.2 ? "translate-x-0" : at > 0.8 ? "-translate-x-full" : "-translate-x-1/2"
  return (
    <div
      role="presentation"
      className={cn("pointer-events-none absolute top-0 z-10 min-w-36 rounded-lg border bg-popover px-3 py-2 text-xs shadow-md", edge)}
      style={{ left: `${at * 100}%` }}
    >
      <p className="mb-1 font-semibold">{title}</p>
      <ul className="space-y-0.5">
        {rows.map((r) => (
          <li key={r.label} className="flex items-center justify-between gap-4 whitespace-nowrap">
            <span className="flex items-center gap-1.5 text-muted-foreground">
              <span className="size-2 rounded-full" style={{ background: r.color }} aria-hidden />
              {r.label}
            </span>
            <span className="font-semibold tabular-nums">{r.value}</span>
          </li>
        ))}
      </ul>
    </div>
  )
}

export function Legend({ items }: { items: { label: string; color: string; dashed?: boolean }[] }) {
  return (
    <ul className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
      {items.map((i) => (
        <li key={i.label} className="flex items-center gap-1.5">
          <span className="h-0.5 w-3 rounded-full" style={{ background: i.dashed ? "transparent" : i.color, borderTop: i.dashed ? `2px dashed ${i.color}` : undefined }} aria-hidden />
          {i.label}
        </li>
      ))}
    </ul>
  )
}

function Grid({ max, format }: { max: number; format: (v: number) => string }) {
  return (
    <>
      {[0, 0.5, 1].map((f) => {
        const y = TOP + PLOT_H - f * PLOT_H
        return (
          <g key={f}>
            <line x1={LEFT} x2={W} y1={y} y2={y} stroke="currentColor" className="text-border" strokeDasharray={f === 0 ? undefined : "3 4"} />
            <text x={LEFT - 6} y={y + 3} textAnchor="end" className="fill-muted-foreground text-[10px] tabular-nums">
              {format(max * f)}
            </text>
          </g>
        )
      })}
    </>
  )
}

function XLabels({ dates }: { dates: string[] }) {
  const last = dates.length - 1
  const at = [0, Math.round(last / 2), last].filter((v, i, a) => a.indexOf(v) === i)
  return (
    <>
      {at.map((i, k) => (
        <text key={i} x={LEFT + ((i + 0.5) / dates.length) * PLOT_W} y={H + 14} textAnchor={k === 0 ? "start" : k === at.length - 1 && at.length > 1 ? "end" : "middle"} className="fill-muted-foreground text-[10px]">
          {fmtDay(dates[i])}
        </text>
      ))}
    </>
  )
}

export type Series = { key: string; label: string; color: string }

/** One bar per day, stacked when there is more than one series. Series are listed bottom to top. */
export function DayBars({
  label,
  series,
  days,
  format = (v) => String(Math.round(v)),
  emptyText,
}: {
  label: string
  series: Series[]
  days: { date: string; values: number[] }[]
  format?: (v: number) => string
  emptyText: string
}) {
  const [hover, setHover] = useState<number | null>(null)
  const totals = days.map((d) => d.values.reduce((a, b) => a + b, 0))
  const max = niceMax(Math.max(0, ...totals))
  const bw = PLOT_W / days.length
  const empty = totals.every((t) => t === 0)
  const shown = hover === null ? null : days[hover]
  return (
    <figure className="space-y-2">
      {series.length > 1 && <Legend items={series.map((s) => ({ label: s.label, color: s.color }))} />}
      <div className="relative">
        {shown && (
          <Tip
            at={(LEFT + (hover! + 0.5) * bw) / W}
            title={fmtDay(shown.date, true)}
            rows={[...series].reverse().map((s, i) => ({ label: s.label, color: s.color, value: format(shown.values[series.length - 1 - i]) }))}
          />
        )}
        <svg viewBox={`0 0 ${W} ${H + 18}`} className="w-full" role="img" aria-label={label} onMouseLeave={() => setHover(null)}>
          <Grid max={max} format={format} />
          {days.map((d, i) => {
            let acc = 0
            return (
              <g key={d.date} onMouseEnter={() => setHover(i)} opacity={hover === null || hover === i ? 1 : 0.5}>
                <rect x={LEFT + i * bw} y={TOP} width={bw} height={PLOT_H} fill="transparent" />
                {series.map((s, k) => {
                  const h = (d.values[k] / max) * PLOT_H
                  const y = TOP + PLOT_H - ((acc += d.values[k]) / max) * PLOT_H
                  return h > 0 ? <rect key={s.key} x={LEFT + i * bw + bw * 0.15} y={y} width={bw * 0.7} height={Math.max(h, 1.5)} rx={2} fill={s.color} stroke="var(--card)" strokeWidth={1} /> : null
                })}
              </g>
            )
          })}
          <XLabels dates={days.map((d) => d.date)} />
        </svg>
        {empty && <p className="absolute inset-x-0 top-1/3 text-center text-sm text-muted-foreground">{emptyText}</p>}
      </div>
      <DataTable caption={label} head={["Day", ...series.map((s) => s.label)]} rows={days.map((d) => [fmtDay(d.date), ...d.values.map(format)])} />
    </figure>
  )
}

export type LinePoint = { date: string; a: number | null; b: number | null }

/** Two lines over the days (median and slowest 1 in 20) with dashed target lines. A day without data leaves a gap. */
export function ReplyLines({
  points,
  targetA,
  targetB,
  names,
  colors,
  emptyText,
}: {
  points: LinePoint[]
  targetA: number
  targetB: number
  names: [string, string]
  colors: [string, string]
  emptyText: string
}) {
  const [hover, setHover] = useState<number | null>(null)
  const ref = useRef<SVGSVGElement>(null)
  const id = useId()
  const data = points.flatMap((p) => [p.a, p.b]).filter((v): v is number => v !== null)
  const max = niceMax(Math.max(targetB * 1.1, ...data))
  const x = (i: number) => LEFT + ((i + 0.5) / points.length) * PLOT_W
  const y = (v: number) => TOP + PLOT_H - (v / max) * PLOT_H
  const path = (pick: (p: LinePoint) => number | null) => {
    let d = ""
    let pen = false
    points.forEach((p, i) => {
      const v = pick(p)
      if (v === null) pen = false
      else {
        d += `${pen ? "L" : "M"}${x(i).toFixed(1)} ${y(v).toFixed(1)}`
        pen = true
      }
    })
    return d
  }
  const dots = (pick: (p: LinePoint) => number | null, color: string) =>
    points.map((p, i) => {
      const v = pick(p)
      const alone = pick(points[i - 1] ?? { date: "", a: null, b: null }) === null && pick(points[i + 1] ?? { date: "", a: null, b: null }) === null
      return v !== null && (alone || points.length <= 14) ? <circle key={p.date} cx={x(i)} cy={y(v)} r={3} fill={color} stroke="var(--card)" strokeWidth={2} /> : null
    })
  const move = (e: React.PointerEvent) => {
    const r = ref.current?.getBoundingClientRect()
    if (!r) return
    const px = ((e.clientX - r.left) / r.width) * W
    setHover(Math.min(points.length - 1, Math.max(0, Math.floor(((px - LEFT) / PLOT_W) * points.length))))
  }
  const empty = data.length === 0
  const shown = hover === null ? null : points[hover]
  return (
    <figure className="space-y-2">
      <Legend
        items={[
          { label: names[0], color: colors[0] },
          { label: names[1], color: colors[1] },
          { label: `Targets: ${fmtMs(targetA)} and ${fmtMs(targetB)}`, color: "var(--muted-foreground)", dashed: true },
        ]}
      />
      <div className="relative">
        {shown && (
          <Tip
            at={x(hover!) / W}
            title={fmtDay(shown.date, true)}
            rows={[
              { label: names[0], color: colors[0], value: shown.a === null ? "No replies" : fmtMs(shown.a) },
              { label: names[1], color: colors[1], value: shown.b === null ? "No replies" : fmtMs(shown.b) },
            ]}
          />
        )}
        <svg ref={ref} viewBox={`0 0 ${W} ${H + 18}`} className="w-full touch-pan-y" role="img" aria-labelledby={`${id}-t`} onPointerMove={move} onPointerLeave={() => setHover(null)}>
          <title id={`${id}-t`}>Reply time per day, median and slowest 1 in 20, against their targets</title>
          <Grid max={max} format={fmtMs} />
          {[targetA, targetB].map((t) => (
            <line key={t} x1={LEFT} x2={W} y1={y(t)} y2={y(t)} stroke="var(--muted-foreground)" strokeWidth={1} strokeDasharray="5 4" opacity={0.7} />
          ))}
          <path d={path((p) => p.b)} fill="none" stroke={colors[1]} strokeWidth={2} strokeLinejoin="round" strokeLinecap="round" />
          <path d={path((p) => p.a)} fill="none" stroke={colors[0]} strokeWidth={2} strokeLinejoin="round" strokeLinecap="round" />
          {dots((p) => p.b, colors[1])}
          {dots((p) => p.a, colors[0])}
          {hover !== null && <line x1={x(hover)} x2={x(hover)} y1={TOP} y2={TOP + PLOT_H} stroke="var(--foreground)" strokeWidth={1} opacity={0.25} />}
          <XLabels dates={points.map((p) => p.date)} />
        </svg>
        {empty && <p className="absolute inset-x-0 top-1/3 text-center text-sm text-muted-foreground">{emptyText}</p>}
      </div>
      <DataTable
        caption="Reply time per day"
        head={["Day", names[0], names[1]]}
        rows={points.map((p) => [fmtDay(p.date), p.a === null ? "none" : fmtMs(p.a), p.b === null ? "none" : fmtMs(p.b)])}
      />
    </figure>
  )
}

/** Horizontal bars, one per row, on one baseline. `note` sits under the label. */
export function BarList({
  rows,
  color = "var(--chart-1)",
  max,
  empty,
}: {
  rows: { label: string; value: number; text: string; note?: string }[]
  color?: string
  max?: number
  empty: string
}) {
  const top = max ?? Math.max(0, ...rows.map((r) => r.value))
  if (rows.length === 0) return <p className="text-sm text-muted-foreground">{empty}</p>
  return (
    <ul className="space-y-3">
      {rows.map((r) => (
        <li key={r.label} className="grid grid-cols-[minmax(0,1fr)_auto] items-baseline gap-x-3 gap-y-1">
          <span className="truncate text-sm">{r.label}</span>
          <span className="text-sm font-semibold tabular-nums">{r.text}</span>
          <div className="col-span-2 h-1.5 overflow-hidden rounded-full bg-muted" role="presentation">
            <div className="h-full rounded-full" style={{ width: `${top ? Math.max(r.value > 0 ? 2 : 0, (r.value / top) * 100) : 0}%`, background: color }} />
          </div>
          {r.note && <span className="col-span-2 text-xs text-muted-foreground">{r.note}</span>}
        </li>
      ))}
    </ul>
  )
}

/** The same numbers as the chart, as a table, for screen readers and keyboard users. The wrapper clips it: a table ignores `sr-only` itself. */
function DataTable({ caption, head, rows }: { caption: string; head: string[]; rows: string[][] }) {
  return (
    <div className="sr-only">
      <table>
        <caption>{caption}</caption>
        <thead>
          <tr>
            {head.map((h) => (
              <th key={h} scope="col">
                {h}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((r, i) => (
            <tr key={i}>
              {r.map((c, j) => (j === 0 ? <th key={j} scope="row">{c}</th> : <td key={j}>{c}</td>))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}
