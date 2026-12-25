"use client"

import { useEffect, useState } from "react"
import { ArrowRight } from "lucide-react"

import { activeStage, engineTotals, median, replyTimings, type EngineEvent, type ReplyTiming } from "@/lib/interview/engine"
import { cn } from "@/lib/utils"

const STAGES = [
  { id: "listen", label: "Listening" },
  { id: "transcribe", label: "Speech to text" },
  { id: "think", label: "Language model" },
  { id: "speak", label: "Voice" },
] as const

const ms = (v: number | null) => (v === null ? "not reported" : v >= 1000 ? `${(v / 1000).toFixed(1)} s` : `${Math.round(v)} ms`)

/** What the system is doing, from real events only. A stage lights up when it is really working; a missing value says so. */
export function EngineRoom({ events, live }: { events: EngineEvent[]; live: boolean }) {
  const [now, setNow] = useState(() => performance.now())
  useEffect(() => {
    if (!live) return
    const id = setInterval(() => setNow(performance.now()), 400) // lets a stage go dark when its work is over
    return () => clearInterval(id)
  }, [live])
  const timings = replyTimings(events)
  const totals = engineTotals(events)
  const stage = live ? activeStage(events, now) : null

  return (
    <div className="mx-auto max-w-3xl space-y-6 p-4 sm:p-6">
      <div className="space-y-1">
        <h2 className="text-sm font-semibold">Engine room</h2>
        <p className="text-sm text-muted-foreground">What is happening behind the scenes. These are the server&apos;s own timings, so they leave out the network.</p>
      </div>

      {live && (
        <ol aria-label="Pipeline" className="flex flex-wrap items-center gap-2">
          {STAGES.map((s, i) => (
            <li key={s.id} className="flex items-center gap-2">
              <span className={cn("rounded-full border px-3 py-1 text-xs font-medium transition-colors", stage === s.id ? "border-primary bg-primary text-primary-foreground" : "bg-card text-muted-foreground")}>{s.label}</span>
              {i < STAGES.length - 1 && (
                // When a real event makes the next stage the active one, a pulse runs along the arrow that leads to it.
                <ArrowRight key={stage === STAGES[i + 1].id ? `on-${events.length}` : "off"} className={cn("size-3.5", stage === STAGES[i + 1].id ? "pipe-pulse text-primary" : "text-border")} aria-hidden />
              )}
            </li>
          ))}
        </ol>
      )}

      <Waterfall timings={timings} />

      <dl className="divide-y rounded-xl border bg-card text-sm shadow-xs">
        <Row k="Replies" v={String(totals.replies)} />
        <Row k="Times you spoke over the interviewer" v={String(totals.interruptions)} />
        <Row k="Errors" v={String(totals.errors)} />
        <Row k="Model" v={totals.model ?? "not reported"} />
        <Row k="Tokens used" v={totals.promptTokens + totals.completionTokens > 0 ? `${totals.promptTokens.toLocaleString()} in, ${totals.completionTokens.toLocaleString()} out` : "not reported"} />
        <Row k="Cost so far" v={totals.cost > 0 ? `$${totals.cost.toFixed(4)}` : "not reported"} />
        <Row k="Median time to first sound" v={ms(median(timings.map((t) => t.firstAudio).filter((v): v is number => v !== null)))} />
      </dl>
    </div>
  )
}

function Row({ k, v }: { k: string; v: string }) {
  return (
    <div className="flex items-center justify-between gap-4 px-4 py-2.5">
      <dt className="text-muted-foreground">{k}</dt>
      <dd className="font-medium tabular-nums">{v}</dd>
    </div>
  )
}

/** One bar for each reply: the wait for the answer to end, the transcript, the first words, the first sound. */
function Waterfall({ timings }: { timings: ReplyTiming[] }) {
  if (timings.length === 0) return <p className="rounded-xl border border-dashed bg-card px-4 py-6 text-center text-sm text-muted-foreground">Timings appear after your first answer.</p>
  const rows = timings.slice(-6)
  // A bar draws once, when its reply first appears. Rows already on screen keep their bars when a new reply arrives.
  const scale = Math.max(1, ...rows.map((t) => (t.wait ?? 0) + (t.stt ?? 0) + (t.firstAudio ?? t.firstToken ?? 0)))
  return (
    <section className="space-y-2" aria-label="Reply timings">
      <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-muted-foreground">
        <Key c="bg-muted-foreground/40" l="End-of-answer wait" />
        <Key c="bg-accent-foreground/50" l="Speech to text" />
        <Key c="bg-primary" l="Model and voice, to the first sound" />
      </div>
      <ul className="space-y-2">
        {rows.map((t) => {
          const parts = [
            { w: t.wait ?? 0, c: "bg-muted-foreground/40" },
            { w: t.stt ?? 0, c: "bg-accent-foreground/50" },
            { w: t.firstAudio ?? t.firstToken ?? 0, c: "bg-primary" },
          ]
          return (
            <li key={t.n} className="grid grid-cols-[4.5rem_1fr_auto] items-center gap-3 text-xs">
              <span className="text-muted-foreground">Reply {t.n}</span>
              <span className="flex h-3 overflow-hidden rounded-full bg-muted" role="img" aria-label={`Wait ${ms(t.wait)}, speech to text ${ms(t.stt)}, first sound ${ms(t.firstAudio)}`}>
                {parts.map((p, i) => (
                  <span key={i} className={cn(p.c, "bar-draw")} style={{ width: `${(p.w / scale) * 100}%`, "--i": i } as React.CSSProperties} />
                ))}
              </span>
              <span className="w-20 text-right font-medium tabular-nums">{t.interrupted ? "interrupted" : t.firstAudio === null ? "not reported" : ms((t.wait ?? 0) + (t.stt ?? 0) + t.firstAudio)}</span>
            </li>
          )
        })}
      </ul>
    </section>
  )
}

function Key({ c, l }: { c: string; l: string }) {
  return (
    <span className="flex items-center gap-1.5">
      <span className={cn("size-2.5 rounded-sm", c)} aria-hidden />
      {l}
    </span>
  )
}
