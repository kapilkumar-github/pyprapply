"use client"

import { useEffect, useRef } from "react"
import Link from "next/link"
import { RotateCcw } from "lucide-react"

import { DemoBar } from "@/components/demo/demo-bar"
import { Button } from "@/components/ui/button"
import { useDemoOptions } from "@/lib/api/demo"
import type { InterviewDetail } from "@/lib/api/interviews"
import { cn } from "@/lib/utils"

/** What a visitor sees when the demo is over. A demo has no report: the transcript, and the way on. */
export function DemoEnd({ detail, onAgain }: { detail: InterviewDetail; onAgain: () => void }) {
  const options = useDemoOptions()
  const heading = useRef<HTMLHeadingElement>(null)
  useEffect(() => heading.current?.focus(), [])
  const turns = detail.turns
  const failed = detail.session.endReason === "fault" || detail.session.status === "failed"
  const again = options.data?.online !== false && options.data?.triesLeft !== 0

  return (
    <>
      <DemoBar />
      <main className="mx-auto w-full max-w-2xl space-y-6 px-4 py-8 sm:py-12">
        <div className="space-y-2">
          <h1 ref={heading} tabIndex={-1} className="text-2xl font-bold tracking-tight outline-none">
            That&apos;s the end of the demo
          </h1>
          <p className="max-w-prose text-sm text-muted-foreground">
            {failed
              ? "Something went wrong on our side, so this one didn't go as it should. Try again."
              : "Here is what was said. A full interview is longer and ends with a written report. This copy is deleted within an hour."}
          </p>
        </div>

        <div className="flex flex-col gap-2 sm:flex-row">
          <Button asChild size="lg">
            <Link href="/signup">Create an account</Link>
          </Button>
          {again ? (
            <Button type="button" size="lg" variant="outline" onClick={onAgain}>
              <RotateCcw data-icon="inline-start" />
              Try again
            </Button>
          ) : (
            options.data?.triesLeft === 0 && <p className="self-center text-sm text-muted-foreground">You&apos;ve used your demos for today.</p>
          )}
        </div>

        {turns.length > 0 ? (
          <section aria-label="Transcript">
            <ol className="divide-y rounded-xl border bg-card shadow-xs">
              {turns.map((t) => (
                <li key={t.seq} className="space-y-0.5 px-4 py-3">
                  <p className={cn("text-xs font-semibold", t.role === "interviewer" ? "text-primary" : "text-muted-foreground")}>{t.role === "interviewer" ? "Interviewer" : "You"}</p>
                  <p className="text-sm">{t.text}</p>
                </li>
              ))}
            </ol>
          </section>
        ) : (
          <p className="rounded-xl border border-dashed bg-card px-4 py-6 text-center text-sm text-muted-foreground">Nothing was recorded in this demo.</p>
        )}
      </main>
    </>
  )
}
