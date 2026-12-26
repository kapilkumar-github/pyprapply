"use client"

import { useEffect, useState } from "react"
import Link from "next/link"
import { useRouter } from "next/navigation"
import { ArrowLeft, ChevronDown, LoaderCircle, RotateCcw, Trash2 } from "lucide-react"
import { toast } from "sonner"

import { EmptyState } from "@/components/common/empty-state"
import { BoardReportView } from "@/components/interview/board-report"
import { EngineRoom } from "@/components/interview/engine-room"
import { StartInterviewPanel } from "@/components/interview/start-panel"
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog"
import { Button } from "@/components/ui/button"
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible"
import { Skeleton } from "@/components/ui/skeleton"
import { ApiError } from "@/lib/api/client"
import {
  levelLabel,
  roundLabel,
  useDeleteInterview,
  useInterview,
  useInterviewEvents,
  useRetryReport,
  type InterviewDetail,
  type Point,
  type Report,
  type Score,
} from "@/lib/api/interviews"
import { timeAgo } from "@/lib/resume/format"
import { cn } from "@/lib/utils"

const clock = (ms: number) => `${Math.floor(ms / 60000)}:${String(Math.floor((ms % 60000) / 1000)).padStart(2, "0")}`
const pct = (x: number) => `${Math.round(x * 100)}%`

/** The feedback report page: written after the interview, every quote checked against the transcript. */
export function ReportView({ id }: { id: string }) {
  const q = useInterview(id)
  if (q.isPending) return <Loading />
  if (q.isError) {
    const gone = q.error instanceof ApiError && q.error.status === 404
    return (
      <EmptyState
        icon={ArrowLeft}
        title={gone ? "Interview not found" : "Couldn't load this interview"}
        description={gone ? "It may have been deleted." : "Check your connection and try again."}
        action={
          gone ? (
            <Button asChild variant="outline">
              <Link href="/mock-interview">Back to interviews</Link>
            </Button>
          ) : (
            <Button type="button" variant="outline" onClick={() => q.refetch()}>
              Try again
            </Button>
          )
        }
      />
    )
  }
  return <Body detail={q.data} />
}

function Loading() {
  return (
    <div className="mx-auto w-full max-w-3xl space-y-4 p-4 sm:p-6" aria-busy="true">
      <Skeleton className="h-8 w-64" />
      <Skeleton className="h-24 w-full rounded-xl" />
      <Skeleton className="h-64 w-full rounded-xl" />
    </div>
  )
}

function Body({ detail }: { detail: InterviewDetail }) {
  const router = useRouter()
  const { session, report, turns } = detail
  const retry = useRetryReport(session.id)
  const remove = useDeleteInterview()
  const [again, setAgain] = useState(false)
  const [confirm, setConfirm] = useState(false)
  const minutes = Math.max(1, Math.round(session.usedSeconds / 60))
  const live = session.status === "live" || session.status === "ready" || session.status === "draft"

  return (
    <div className="mx-auto w-full max-w-3xl space-y-8 p-4 sm:p-6">
      <div className="space-y-3">
        <Button asChild variant="ghost" size="sm" className="-ml-2">
          <Link href="/mock-interview">
            <ArrowLeft data-icon="inline-start" />
            Interviews
          </Link>
        </Button>
        <div className="flex flex-wrap items-end justify-between gap-3">
          <div className="space-y-1">
            <h1 className="text-2xl font-bold tracking-tight">
              {roundLabel(session.round)}
              {session.company && <span className="font-normal text-muted-foreground"> · {session.company}</span>}
            </h1>
            <p className="text-sm text-muted-foreground">
              {levelLabel(session.level)} · {minutes} of {session.minutes} minutes · {timeAgo(session.createdAt)}
            </p>
          </div>
          <div className="flex items-center gap-2">
            {session.resumeId && (
              <Button type="button" variant="outline" onClick={() => setAgain(true)}>
                <RotateCcw data-icon="inline-start" />
                Practise again
              </Button>
            )}
            <Button type="button" variant="ghost" size="icon" aria-label="Delete this interview" onClick={() => setConfirm(true)}>
              <Trash2 />
            </Button>
          </div>
        </div>
      </div>

      {live ? (
        <EmptyState
          icon={RotateCcw}
          title="This interview isn't finished"
          description="The report is written once the interview ends."
          action={
            <Button asChild>
              <Link href={`/interview/${session.id}`}>{session.status === "live" ? "Continue the interview" : "Open the interview"}</Link>
            </Button>
          }
        />
      ) : session.reportStatus === "pending" || session.reportStatus === "running" ? (
        <div className="space-y-3 rounded-xl border bg-card p-6 shadow-xs" role="status" aria-busy="true">
          <p className="flex items-center gap-2 text-sm font-medium">
            <LoaderCircle className="size-4 animate-spin" aria-hidden /> Writing your feedback…
          </p>
          <p className="text-sm text-muted-foreground">This usually takes under a minute. You can leave this page; it will be here when you come back.</p>
          <Skeleton className="h-4 w-3/4" />
          <Skeleton className="h-4 w-2/3" />
        </div>
      ) : session.reportStatus === "failed" ? (
        <EmptyState
          icon={RotateCcw}
          title="The feedback couldn't be written"
          description="Your transcript is safe. Try again, and if it keeps failing, come back later."
          action={
            <Button type="button" variant="outline" disabled={retry.isPending} onClick={() => retry.mutate(undefined, { onError: () => toast.error("Couldn't ask again. Try in a moment.") })}>
              {retry.isPending && <LoaderCircle className="animate-spin" data-icon="inline-start" />}
              Try again
            </Button>
          }
        />
      ) : report ? (
        <ReportBody id={session.id} report={report} />
      ) : (
        <p className="rounded-xl border border-dashed bg-card px-4 py-8 text-center text-sm text-muted-foreground">There is no feedback for this interview.</p>
      )}

      <section className="space-y-2" aria-labelledby="transcript-h">
        <Collapsible>
          <CollapsibleTrigger className="group flex w-full items-center justify-between rounded-lg px-1 py-1.5 text-left outline-none focus-visible:ring-3 focus-visible:ring-ring/50">
            <h2 id="transcript-h" className="text-sm font-semibold">
              Transcript <span className="font-normal text-muted-foreground">({turns.length})</span>
            </h2>
            <ChevronDown className="size-4 text-muted-foreground transition-transform group-data-[panel-open]:rotate-180 group-aria-expanded:rotate-180" aria-hidden />
          </CollapsibleTrigger>
          <CollapsibleContent>
            {turns.length === 0 ? (
              <p className="py-3 text-sm text-muted-foreground">Nothing was said in this interview.</p>
            ) : (
              <ol className="mt-2 divide-y rounded-xl border bg-card shadow-xs">
                {turns.map((t) => (
                  <li key={t.seq} className="space-y-0.5 px-4 py-3">
                    <p className="text-[11px] font-bold tracking-wider text-muted-foreground uppercase">
                      {t.role === "interviewer" ? "Interviewer" : "You"} · {clock(t.endedMs)}
                      {t.interrupted && <span className="ml-2 font-medium tracking-normal normal-case">(you spoke over this)</span>}
                    </p>
                    <p className="text-sm">{t.text}</p>
                  </li>
                ))}
              </ol>
            )}
          </CollapsibleContent>
        </Collapsible>
      </section>

      {session.status === "ended" && <Replay id={session.id} />}

      {session.resumeId && <StartInterviewPanel open={again} onOpenChange={setAgain} resumeId={session.resumeId} />}
      <AlertDialog open={confirm} onOpenChange={setConfirm}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Delete this interview?</AlertDialogTitle>
            <AlertDialogDescription>This permanently deletes the transcript, your notes and the feedback. You can&apos;t undo this.</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              onClick={() =>
                remove.mutate(session.id, {
                  onSuccess: () => {
                    toast.success("Interview deleted")
                    router.push("/mock-interview")
                  },
                  onError: () => toast.error("Couldn't delete it. Try again."),
                })
              }
            >
              Delete
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}

/** True the first time this report is opened on this device, so the scores draw in once and a second visit shows everything at once. */
function useFirstView(id: string) {
  const key = `pypr.report.seen.${id}`
  const [first] = useState(() => {
    try {
      return window.localStorage.getItem(key) === null
    } catch {
      return false
    }
  })
  useEffect(() => {
    try {
      window.localStorage.setItem(key, "1")
    } catch {}
  }, [key])
  return first
}

function ReportBody({ id, report: raw }: { id: string; report: Report }) {
  const first = useFirstView(id)
  // Older reports may hold nulls where a list is empty.
  const report: Report = { ...raw, scores: raw.scores ?? [], worked: raw.worked ?? [], improve: raw.improve ?? [], practise: raw.practise ?? [], coverage: raw.coverage ?? [] }
  return (
    <div className="space-y-8">
      <section className="space-y-2">
        <p className="max-w-prose text-[15px] leading-relaxed">{report.summary}</p>
        {!report.assessed && !report.short && <p className="text-sm text-muted-foreground">The written assessment wasn&apos;t available, so only the counted parts are shown below.</p>}
      </section>

      {report.board && <BoardReportView board={report.board} />}
      {report.code && <CodeSection code={report.code} />}

      {report.short ? null : (
        <>
          {report.assessed && <Scores scores={report.scores} animate={first} />}
          {report.worked.length > 0 && <Points title="What worked" items={report.worked} />}
          {report.improve.length > 0 && <Points title="What to improve" items={report.improve} />}
          {report.tighter && (
            <section className="space-y-2">
              <h2 className="text-sm font-semibold">A tighter version of your weakest answer</h2>
              <div className="grid gap-3 sm:grid-cols-2">
                <div className="space-y-1 rounded-xl border bg-card p-4 shadow-xs">
                  <p className="text-xs font-semibold text-muted-foreground">What you said</p>
                  <p className="text-sm">&ldquo;{report.tighter.original}&rdquo;</p>
                </div>
                <div className="space-y-1 rounded-xl border border-primary/40 bg-accent p-4">
                  <p className="text-xs font-semibold text-accent-foreground">Tighter</p>
                  <p className="text-sm">{report.tighter.better}</p>
                </div>
              </div>
            </section>
          )}
        </>
      )}

      <Habits report={report} />
      <Coverage report={report} />

      {report.practise.length > 0 && (
        <section className="space-y-2">
          <h2 className="text-sm font-semibold">Practise next</h2>
          <ol className="list-decimal space-y-1.5 pl-5 text-sm marker:font-semibold marker:text-muted-foreground">
            {report.practise.map((p) => (
              <li key={p}>{p}</li>
            ))}
          </ol>
        </section>
      )}
      <p className="text-xs text-muted-foreground">{report.notice}</p>
    </div>
  )
}

function Scores({ scores, animate }: { scores: Score[]; animate: boolean }) {
  return (
    <section className="space-y-2">
      <h2 className="text-sm font-semibold">How you did, for this level</h2>
      <ul className="divide-y rounded-xl border bg-card shadow-xs">
        {scores.map((s, row) => (
          <li key={s.area} className="space-y-1 px-4 py-3">
            <div className="flex items-center justify-between gap-3">
              <span className="text-sm font-medium">{s.area}</span>
              {s.score === null ? (
                <span className="text-xs text-muted-foreground">Not covered</span>
              ) : (
                <span className="flex items-center gap-2" role="img" aria-label={`${s.score} out of 5`}>
                  <span className="flex gap-0.5" aria-hidden>
                    {[1, 2, 3, 4, 5].map((n) => (
                      <span key={n} className={cn("h-1.5 w-5 rounded-full", n <= s.score! ? "bg-primary" : "bg-muted", animate && n <= s.score! && "bar-draw")} style={{ "--i": row * 2 + n } as React.CSSProperties} />
                    ))}
                  </span>
                  <span className="text-xs font-semibold tabular-nums">{s.score}/5</span>
                </span>
              )}
            </div>
            {s.score !== null && s.evidence && (
              <p className={cn("text-sm text-muted-foreground", animate && "motion-safe:animate-in motion-safe:duration-(--dur-slow) motion-safe:fade-in-0 motion-safe:fill-mode-backwards")} style={animate ? { animationDelay: `${(scores.length * 2 + 4) * 60}ms` } : undefined}>
                &ldquo;{s.evidence}&rdquo;
              </p>
            )}
            {s.note && <p className="text-sm">{s.note}</p>}
          </li>
        ))}
      </ul>
    </section>
  )
}

function Points({ title, items }: { title: string; items: Point[] }) {
  return (
    <section className="space-y-2">
      <h2 className="text-sm font-semibold">{title}</h2>
      <ul className="divide-y rounded-xl border bg-card shadow-xs">
        {items.map((p) => (
          <li key={p.quote} className="space-y-1 px-4 py-3">
            <p className="text-sm">{p.text}</p>
            <p className="text-sm text-muted-foreground">
              &ldquo;{p.quote}&rdquo;
              {p.atMs > 0 && <span className="ml-2 text-xs tabular-nums">at {clock(p.atMs)}</span>}
            </p>
          </li>
        ))}
      </ul>
    </section>
  )
}

function Habits({ report }: { report: Report }) {
  const h = report.habits
  if (h.answerCount === 0) return null
  const rows: [string, string][] = [
    ["Your share of the talking", pct(h.talkShare)],
    ["Longest answer", `about ${Math.max(1, Math.round(h.longestAnswerSeconds / 6) / 10)} min (${h.longestAnswerWords} words)`],
    ["Filler words", `${h.fillersPer100Words.toFixed(1)} per 100 words${h.fillerTop ? `, most often “${h.fillerTop}”` : ""}`],
    ["Answers that gave a number", pct(h.answersWithNumbers)],
  ]
  return (
    <section className="space-y-2">
      <h2 className="text-sm font-semibold">How you spoke</h2>
      <dl className="divide-y rounded-xl border bg-card shadow-xs">
        {rows.map(([k, v]) => (
          <div key={k} className="flex items-center justify-between gap-4 px-4 py-2.5 text-sm">
            <dt className="text-muted-foreground">{k}</dt>
            <dd className="font-medium tabular-nums">{v}</dd>
          </div>
        ))}
      </dl>
      <p className="text-xs text-muted-foreground">Counted from the transcript. Lengths are estimated from word counts.</p>
    </section>
  )
}

function Coverage({ report }: { report: Report }) {
  if (report.coverage.length === 0) return null
  const missed = report.coverage.filter((c) => !c.reached)
  if (missed.length === 0) return null
  return (
    <section className="space-y-2">
      <h2 className="text-sm font-semibold">Not reached</h2>
      <p className="text-sm text-muted-foreground">The interview ended before {missed.map((m) => m.part.toLowerCase()).join(", ")}. These never lower a score.</p>
    </section>
  )
}

/** The engine room after the call: why each reply was fast or slow. There is no audio, because none is stored. */
function Replay({ id }: { id: string }) {
  const [open, setOpen] = useState(false)
  const events = useInterviewEvents(id, open)
  return (
    <section className="space-y-2" aria-labelledby="replay-h">
      <Collapsible open={open} onOpenChange={setOpen}>
        <CollapsibleTrigger className="group flex w-full items-center justify-between rounded-lg px-1 py-1.5 text-left outline-none focus-visible:ring-3 focus-visible:ring-ring/50">
          <h2 id="replay-h" className="text-sm font-semibold">
            Engine room
          </h2>
          <ChevronDown className="size-4 text-muted-foreground transition-transform group-aria-expanded:rotate-180" aria-hidden />
        </CollapsibleTrigger>
        <CollapsibleContent>
          {events.isPending ? <Skeleton className="mt-2 h-32 w-full rounded-xl" /> : events.isError ? <p className="py-3 text-sm text-destructive">Couldn&apos;t load the timings.</p> : <EngineRoom events={events.data} live={false} />}
        </CollapsibleContent>
      </Collapsible>
    </section>
  )
}

/** Counted by the server from its own judge and the hints the interviewer gave, never by a model. */
function CodeSection({ code }: { code: NonNullable<Report["code"]> }) {
  const rows: [string, string][] = [
    ["Runs and submits", `${code.runs} runs, ${code.submits} submits`],
    code.submits > 0 ? ["Best submit", `${code.bestPassed} of ${code.total} tests`] : ["Best submit", "You didn't submit"],
    ...(code.stages ? ([["Stages cleared", `${code.stagesCleared ?? 0} of ${code.stages}`]] as [string, string][]) : []),
    ["Hints from the interviewer", String(code.hints)],
    ["Solved", code.solved ? "Yes" : "Not fully"],
  ]
  return (
    <section className="space-y-2" aria-labelledby="code-h">
      <h2 id="code-h" className="text-sm font-semibold">
        Your code
      </h2>
      <dl className="divide-y rounded-xl border bg-card shadow-xs">
        {rows.map(([k, v]) => (
          <div key={k} className="flex items-center justify-between gap-4 px-4 py-2.5 text-sm">
            <dt className="text-muted-foreground">{k}</dt>
            <dd className="font-medium tabular-nums">{v}</dd>
          </div>
        ))}
      </dl>
      <p className="text-xs text-muted-foreground">Counted from the tests the server ran, not estimated.</p>
    </section>
  )
}
