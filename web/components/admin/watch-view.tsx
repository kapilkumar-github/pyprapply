"use client"

import type { UseQueryResult } from "@tanstack/react-query"
import { ArrowDown, ArrowUp, CircleAlert, CircleCheck, CircleDashed, Hourglass } from "lucide-react"

import { Segmented } from "@/components/common/segmented"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import type { AdminWatch, WatchRange, WatchTarget } from "@/lib/api/admin"
import { roundLabel, type RoundKey } from "@/lib/api/interviews"
import { cn } from "@/lib/utils"

import { BarList, DayBars, ReplyLines, fmtDay, fmtMs, fmtUsd } from "./charts"

const RANGES = [
  { id: "7", name: "7 days" },
  { id: "30", name: "30 days" },
  { id: "90", name: "90 days" },
] as const

const END_LABEL: Record<string, string> = {
  user: "The candidate ended it",
  time: "Reached the time limit",
  fault: "Our system failed",
  abandoned: "Went quiet (tab closed or connection lost)",
  unknown: "No reason recorded",
}
const STAGE_LABEL: Record<string, string> = { stt: "Speech to text", llm: "Model", tts: "Voice", unknown: "Not named" }
const REPORT_LABEL: Record<string, string> = { ready: "Ready", pending: "Waiting to be written", running: "Being written", failed: "Failed after 3 tries", none: "Not started" }

const pct = (v: number) => `${v < 10 && v > 0 ? v.toFixed(1) : Math.round(v)}%`
function show(unit: WatchTarget["unit"], v: number) {
  return unit === "pct" ? pct(v) : unit === "ms" ? fmtMs(v) : fmtUsd(v)
}

/** Interview health: are we on target, what changed, and where the time and money go. */
export function WatchView({ query, days, onDays }: { query: UseQueryResult<AdminWatch>; days: WatchRange; onDays: (d: WatchRange) => void }) {
  const w = query.data
  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <Segmented label="Period" value={String(days) as "7" | "30" | "90"} options={RANGES} onChange={(v) => onDays(Number(v) as WatchRange)} />
        {w && <LiveNow live={w.live} updatedAt={w.updatedAt} fetching={query.isFetching} />}
      </div>

      {query.isError && !w ? (
        <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border bg-card p-6 text-sm">
          <p className="text-muted-foreground">Couldn&apos;t load the interview figures.</p>
          <Button variant="outline" size="sm" onClick={() => query.refetch()}>
            Try again
          </Button>
        </div>
      ) : !w ? (
        <div className="space-y-4" aria-busy="true" aria-label="Loading interview figures">
          <Skeleton className="h-80 rounded-xl" />
          <div className="grid gap-4 lg:grid-cols-2">
            <Skeleton className="h-64 rounded-xl" />
            <Skeleton className="h-64 rounded-xl" />
          </div>
        </div>
      ) : (
        <Content w={w} stale={query.isError} />
      )}
    </div>
  )
}

function LiveNow({ live, updatedAt, fetching }: { live: AdminWatch["live"]; updatedAt: string; fetching: boolean }) {
  const busy = live.live + live.queued > 0
  return (
    <p className="flex items-center gap-2 text-xs text-muted-foreground" aria-live="polite">
      <span className={cn("size-2 rounded-full", busy ? "bg-success" : "bg-border")} aria-hidden />
      <span>
        {busy ? `${live.live} in a call, ${live.queued} waiting` : "No calls right now"}
        <span aria-hidden> · </span>
        <span className={cn(fetching && "opacity-60")}>updated {new Date(updatedAt).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })}</span>
      </span>
    </p>
  )
}

function Content({ w, stale }: { w: AdminWatch; stale: boolean }) {
  const none = w.funnel[0].count === 0
  const started = w.funnel[1].count
  const replyBy = w.daily.map((d) => ({ date: d.date, a: d.replyP50, b: d.replyP95 }))
  const stageTop = Math.max(0, ...w.stages.map((s) => s.p95))
  return (
    <>
      {stale && <p className="rounded-lg border border-warning/40 bg-warning/10 px-3 py-2 text-xs">Showing the last figures that loaded. The latest refresh failed.</p>}
      <Section title="Are we on target?" hint={`${fmtDay(w.from)} to ${fmtDay(w.to)}, compared with the ${w.days} days before`}>
        {none && <p className="border-b px-4 py-3 text-sm text-muted-foreground">No interviews were created in this period yet. Each figure appears once there is something to measure.</p>}
        <ul className="divide-y">
          {w.targets.map((t) => (
            <TargetRow key={t.key} t={t} />
          ))}
        </ul>
      </Section>

      <div className="grid gap-4 lg:grid-cols-2">
        <Panel title="Interviews per day" subtitle="by how each one ended">
          <DayBars
            label="Interviews per day, by how they ended"
            emptyText="No interviews in this period."
            series={[
              { key: "completed", label: "Ended normally", color: "var(--chart-1)" },
              { key: "other", label: "Ended early", color: "var(--muted-foreground)" },
              { key: "faulted", label: "Lost to our system", color: "var(--destructive)" },
            ]}
            days={w.daily.map((d) => ({ date: d.date, values: [d.completed, d.other, d.faulted] }))}
          />
        </Panel>
        <Panel title="Reply time" subtitle="from the end of the candidate's answer to the first sound">
          <ReplyLines points={replyBy} targetA={1700} targetB={2800} names={["Median", "Slowest 1 in 20"]} colors={["var(--chart-1)", "var(--chart-2)"]} emptyText="No replies measured in this period." />
        </Panel>

        <Panel title="Where the reply time goes" subtitle="median, with the slowest 1 in 20 beneath">
          <BarList
            empty="No replies measured in this period."
            max={stageTop}
            rows={w.stages.map((s) => ({ label: s.label, value: s.p50, text: fmtMs(s.p50), note: `slowest 1 in 20: ${fmtMs(s.p95)} · ${s.samples} measured` }))}
          />
        </Panel>
        <Panel title="How far people get" subtitle="interviews created in this period">
          <BarList
            empty="No interviews in this period."
            max={w.funnel[0].count}
            rows={w.funnel.map((s, i) => ({
              label: s.label,
              value: s.count,
              text: s.count.toLocaleString(),
              note: i === 0 || w.funnel[i - 1].count === 0 ? undefined : `${pct((s.count / w.funnel[i - 1].count) * 100)} of the step before`,
            }))}
          />
        </Panel>

        <Panel title="Model spend per day" subtitle="all interview model calls, in US dollars">
          <DayBars label="Model spend per day" emptyText="No model calls in this period." series={[{ key: "spend", label: "Spend", color: "var(--chart-1)" }]} days={w.daily.map((d) => ({ date: d.date, values: [d.spendUsd] }))} format={fmtUsd} />
        </Panel>
        <Panel title="What the spend is for" subtitle={`${fmtUsd(w.spend.totalUsd)} over ${w.spend.modelCalls.toLocaleString()} calls · ${fmtUsd(w.spend.todayUsd)} today`}>
          <div className="space-y-5">
            <BarList empty="No model calls in this period." rows={w.spend.byPurpose.map((a) => ({ label: PURPOSE[a.name] ?? a.name, value: a.usd, text: fmtUsd(a.usd), note: `${a.calls.toLocaleString()} calls` }))} />
            {w.spend.byModel.length > 0 && (
              <div className="space-y-2 border-t pt-4">
                <h3 className="text-xs font-semibold text-muted-foreground">By model</h3>
                <ul className="space-y-1 text-sm">
                  {w.spend.byModel.map((m) => (
                    <li key={m.name} className="flex justify-between gap-3">
                      <span className="truncate">{m.name}</span>
                      <span className="tabular-nums text-muted-foreground">
                        {fmtUsd(m.usd)} · {m.calls.toLocaleString()} calls
                      </span>
                    </li>
                  ))}
                </ul>
              </div>
            )}
          </div>
        </Panel>
      </div>

      <Section title="By round" hint={started ? `${started} started` : undefined}>
        {w.rounds.length === 0 ? (
          <p className="px-4 py-6 text-sm text-muted-foreground">No interviews in this period.</p>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full min-w-xl text-sm">
              <thead className="text-left text-xs text-muted-foreground">
                <tr className="border-b">
                  <th scope="col" className="px-4 py-2 font-semibold">Round</th>
                  <th scope="col" className="px-4 py-2 text-right font-semibold">Started</th>
                  <th scope="col" className="px-4 py-2 text-right font-semibold">Ended normally</th>
                  <th scope="col" className="px-4 py-2 text-right font-semibold">Average length</th>
                  <th scope="col" className="px-4 py-2 text-right font-semibold">Model cost each</th>
                </tr>
              </thead>
              <tbody className="divide-y tabular-nums">
                {w.rounds.map((r) => (
                  <tr key={r.round}>
                    <th scope="row" className="px-4 py-2.5 text-left font-medium">{roundLabel(r.round as RoundKey) ?? r.round}</th>
                    <td className="px-4 py-2.5 text-right">{r.started}</td>
                    <td className="px-4 py-2.5 text-right">{r.completedRate === null ? "–" : `${pct(r.completedRate)} (${r.completed} of ${r.finished})`}</td>
                    <td className="px-4 py-2.5 text-right">{r.started ? `${Math.round(r.avgMinutes)} min` : "–"}</td>
                    <td className="px-4 py-2.5 text-right">{r.costPerStart === null ? "–" : fmtUsd(r.costPerStart)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Section>

      <div className="grid gap-4 md:grid-cols-3">
        <Panel title="Why interviews ended">
          <Counts rows={w.ends} labels={END_LABEL} empty="No finished interviews." bad={["fault"]} />
        </Panel>
        <Panel title="Errors during calls" subtitle="by stage">
          <Counts rows={w.errors} labels={STAGE_LABEL} empty="No errors recorded." bad={Object.keys(STAGE_LABEL)} />
        </Panel>
        <Panel title="Feedback reports">
          <Counts rows={w.reports} labels={REPORT_LABEL} empty="No finished interviews." bad={["failed"]} />
        </Panel>
      </div>

      <Panel title="Public demo" subtitle="the page for visitors with no account; left out of every number above">
        <dl className="grid grid-cols-2 gap-x-6 gap-y-3 text-sm sm:grid-cols-5">
          {[
            ["Started", String(w.demo.starts)],
            ["Finished", String(w.demo.completed)],
            ["Resumes uploaded", String(w.demo.uploads)],
            ["Minutes spoken", w.demo.minutes.toFixed(1)],
            ["Model cost", fmtUsd(w.demo.costUsd)],
          ].map(([k, v]) => (
            <div key={k}>
              <dt className="text-xs text-muted-foreground">{k}</dt>
              <dd className="font-semibold tabular-nums">{v}</dd>
            </div>
          ))}
        </dl>
      </Panel>
    </>
  )
}

const PURPOSE: Record<string, string> = { plan: "Planning the interview", reply: "Replies during the call", report: "Writing the report" }

function Section({ title, hint, children }: { title: string; hint?: string; children: React.ReactNode }) {
  return (
    <section className="overflow-hidden rounded-xl border bg-card shadow-xs">
      <div className="flex flex-wrap items-baseline justify-between gap-x-4 border-b px-4 py-3">
        <h2 className="text-sm font-bold">{title}</h2>
        {hint && <p className="text-xs text-muted-foreground">{hint}</p>}
      </div>
      {children}
    </section>
  )
}

function Panel({ title, subtitle, children }: { title: string; subtitle?: string; children: React.ReactNode }) {
  return (
    <section className="space-y-3 rounded-xl border bg-card p-4 shadow-xs">
      <div>
        <h2 className="text-sm font-bold">{title}</h2>
        {subtitle && <p className="text-xs text-muted-foreground">{subtitle}</p>}
      </div>
      {children}
    </section>
  )
}

function Counts({ rows, labels, empty, bad }: { rows: { name: string; count: number }[]; labels: Record<string, string>; empty: string; bad: string[] }) {
  if (rows.length === 0) return <p className="text-sm text-muted-foreground">{empty}</p>
  return (
    <ul className="divide-y text-sm">
      {rows.map((r) => (
        <li key={r.name} className="flex items-center justify-between gap-3 py-2 first:pt-0 last:pb-0">
          <span className={cn(bad.includes(r.name) && "text-destructive")}>{labels[r.name] ?? r.name}</span>
          <span className="font-semibold tabular-nums">{r.count.toLocaleString()}</span>
        </li>
      ))}
    </ul>
  )
}

const SAMPLE_OF: Record<WatchTarget["key"], string> = {
  normal_end: "finished interviews",
  fault: "finished interviews",
  reply_p50: "replies",
  reply_p95: "replies",
  repeat: "people",
  cost: "started interviews",
}

const STATUS = {
  met: { icon: CircleCheck, text: "On target", tone: "text-success" },
  miss: { icon: CircleAlert, text: "Off target", tone: "text-destructive" },
  early: { icon: Hourglass, text: "Too few to judge", tone: "text-warning" },
  nodata: { icon: CircleDashed, text: "No data yet", tone: "text-muted-foreground" },
} as const

function TargetRow({ t }: { t: WatchTarget }) {
  const s = STATUS[t.status]
  const goal = `${t.goal === "atLeast" ? "At least" : "Under"} ${show(t.unit, t.target)}`
  return (
    <li className="grid gap-x-6 gap-y-1 px-4 py-3.5 sm:grid-cols-[minmax(0,1.4fr)_minmax(0,1fr)_minmax(0,1fr)_11rem] sm:items-center">
      <div className="min-w-0">
        <p className="text-sm font-semibold">{t.label}</p>
        <p className="text-xs text-muted-foreground">{t.note}</p>
      </div>
      <p className="flex items-baseline gap-2">
        <span className="text-2xl font-bold tracking-tight tabular-nums">{t.value === null ? "–" : show(t.unit, t.value)}</span>
        <Change t={t} />
      </p>
      <p className="text-xs text-muted-foreground">
        {goal}
        {t.sample > 0 && (
          <span className="block">
            from {t.sample.toLocaleString()} {SAMPLE_OF[t.key]}
          </span>
        )}
      </p>
      <p className={cn("flex items-center gap-1.5 text-sm font-medium sm:justify-end", s.tone)}>
        <s.icon className="size-4 shrink-0" aria-hidden />
        {s.text}
      </p>
    </li>
  )
}

/** The change since the period before. Up is good or bad depending on the figure, so the colour follows the goal, and the words are there too. */
function Change({ t }: { t: WatchTarget }) {
  if (t.value === null || t.previous === null) return null
  const diff = t.unit === "pct" ? t.value - t.previous : t.previous === 0 ? 0 : ((t.value - t.previous) / t.previous) * 100
  if (Math.abs(diff) < 0.5) return <span className="text-xs text-muted-foreground">no change</span>
  const better = t.goal === "atLeast" ? diff > 0 : diff < 0
  const Icon = diff > 0 ? ArrowUp : ArrowDown
  const amount = t.unit === "pct" ? `${Math.abs(diff).toFixed(0)} pts` : `${Math.abs(diff).toFixed(0)}%`
  return (
    <span className={cn("flex items-center gap-0.5 text-xs font-medium", better ? "text-success" : "text-destructive")}>
      <Icon className="size-3" aria-hidden />
      <span className="sr-only">{diff > 0 ? "up" : "down"}, {better ? "better" : "worse"}, </span>
      {amount}
    </span>
  )
}
