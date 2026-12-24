"use client"

import Link from "next/link"
import { ArrowLeft, CircleCheck } from "lucide-react"

import { Button } from "@/components/ui/button"
import { roundLabel, type InterviewDetail } from "@/lib/api/interviews"

const REASON: Record<string, string> = {
  time: "The time was up.",
  user: "You ended it.",
}

/** After the interview: what happened and the transcript. Written feedback comes in a later release. */
export function Ended({ detail }: { detail: InterviewDetail }) {
  const { session, turns } = detail
  const failed = session.status === "failed"
  const minutes = Math.max(1, Math.round(session.usedSeconds / 60))
  return (
    <div className="mx-auto w-full max-w-3xl space-y-6 px-4 py-10">
      <div className="space-y-1">
        <h1 className="flex items-center gap-2 text-2xl font-bold tracking-tight">
          <CircleCheck className="size-6 text-success" aria-hidden />
          {failed ? "This interview didn't finish" : "Interview finished"}
        </h1>
        <p className="text-sm text-muted-foreground">
          {roundLabel(session.round)}, {minutes} {minutes === 1 ? "minute" : "minutes"} of {session.minutes}. {REASON[session.endReason] ?? ""}
        </p>
      </div>

      <section className="space-y-3">
        <h2 className="text-sm font-semibold">Transcript</h2>
        {turns.length === 0 ? (
          <p className="rounded-xl border border-dashed bg-card px-4 py-8 text-center text-sm text-muted-foreground">Nothing was said in this interview.</p>
        ) : (
          <ol className="divide-y rounded-xl border bg-card shadow-xs">
            {turns.map((t) => (
              <li key={t.seq} className="space-y-0.5 px-4 py-3">
                <p className="text-[11px] font-bold tracking-wider text-muted-foreground uppercase">
                  {t.role === "interviewer" ? "Interviewer" : "You"}
                  {t.interrupted && <span className="ml-2 font-medium normal-case tracking-normal">(you spoke over this)</span>}
                </p>
                <p className="text-sm">{t.text}</p>
              </li>
            ))}
          </ol>
        )}
      </section>

      <div className="flex flex-wrap items-center gap-3">
        <Button asChild>
          <Link href="/mock-interview">
            <ArrowLeft data-icon="inline-start" />
            Back to interviews
          </Link>
        </Button>
        <p className="text-sm text-muted-foreground">Written feedback on your answers isn&apos;t available yet.</p>
      </div>
    </div>
  )
}
