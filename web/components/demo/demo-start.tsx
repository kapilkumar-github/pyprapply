"use client"

import { useRef, useState } from "react"
import Link from "next/link"
import { Check, Cpu, FileText, LoaderCircle, Upload, WifiOff } from "lucide-react"
import { toast } from "sonner"

import { DemoBar } from "@/components/demo/demo-bar"
import { DEMO_NOTICE, UPLOAD_NOTE } from "@/components/demo/copy"
import { EmptyState } from "@/components/common/empty-state"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { ApiError, errorMessage, fieldErrors } from "@/lib/api/client"
import { readDemoResume, useCreateDemo, useDemoOptions } from "@/lib/api/demo"
import type { Interview } from "@/lib/api/interviews"
import { UPLOAD_ACCEPT } from "@/lib/api/resumes"
import { cn } from "@/lib/utils"

type Choice = "owner" | "upload"

/**
 * The start of the public demo: the form of "Start interview" with the choices the demo fixes shown as fixed. The sample resume is selected;
 * the visitor can use their own instead, and switch back.
 */
export function DemoStart({ onCreated }: { onCreated: (interview: Interview) => void }) {
  const options = useDemoOptions()
  const create = useCreateDemo()
  const file = useRef<HTMLInputElement>(null)
  const [picked, setPicked] = useState<Choice>("owner")
  const [mine, setMine] = useState<{ id: string; name: string } | null>(null)
  const [reading, setReading] = useState(false)
  const [uploadError, setUploadError] = useState<string | null>(null)
  const [refused, setRefused] = useState<string | null>(null)

  const o = options.data
  const owner = o?.owner
  // With no sample resume the only choice is to upload one.
  const choice: Choice = mine && (picked === "upload" || !owner) ? "upload" : "owner"

  const upload = async (f: File | undefined) => {
    if (!f) return
    setReading(true)
    setUploadError(null)
    try {
      const read = await readDemoResume(f)
      setMine(read)
      setPicked("upload")
    } catch (err) {
      setUploadError(fieldErrors(err).file ?? errorMessage(err) ?? "Couldn't read that file.")
    } finally {
      setReading(false)
      if (file.current) file.current.value = ""
    }
  }

  const noTries = o?.triesLeft === 0
  const canStart = !!o?.online && !noTries && !reading && !create.isPending && (choice === "owner" ? !!owner : !!mine)

  const start = async () => {
    setRefused(null)
    try {
      onCreated(await create.mutateAsync({ resume: choice, importId: choice === "upload" ? mine?.id : undefined }))
    } catch (err) {
      if (err instanceof ApiError && err.code === "demo_offline") void options.refetch()
      else if (err instanceof ApiError && err.code === "demo_limit") setRefused(err.message)
      else toast.error(errorMessage(err) ?? fieldErrors(err).resume ?? "Couldn't start the demo. Try again.")
    }
  }

  return (
    <>
      <DemoBar />
      <main className="mx-auto w-full max-w-2xl space-y-6 px-4 py-8 sm:py-12">
        <div className="space-y-2">
          <h1 className="text-2xl font-bold tracking-tight">Try a mock interview</h1>
          <p className="max-w-prose text-sm text-muted-foreground">
            A two-minute spoken interview with an AI hiring manager, who asks about the work on a resume. No account needed.
          </p>
        </div>

        <p className="flex items-start gap-2.5 rounded-lg border bg-card px-3 py-2.5 text-sm font-medium">
          <Cpu className="mt-0.5 size-4 shrink-0 text-primary" aria-hidden />
          <span>
            {DEMO_NOTICE} <span className="font-normal text-muted-foreground">Replies can take a few seconds.</span>
          </span>
        </p>

        {options.isError ? (
          <EmptyState
            icon={WifiOff}
            title="Couldn't load the demo"
            description="Check your connection and try again."
            action={
              <Button type="button" variant="outline" onClick={() => options.refetch()}>
                Try again
              </Button>
            }
          />
        ) : !o ? (
          <div className="space-y-3 rounded-xl border bg-card p-4" aria-busy="true">
            <Skeleton className="h-4 w-24" />
            <Skeleton className="h-16 w-full rounded-lg" />
            <Skeleton className="h-9 w-40" />
          </div>
        ) : !o.online ? (
          <EmptyState
            icon={WifiOff}
            title="The demo is offline right now"
            description="Come back in a little while, or log in to use the full product."
            action={
              <Button asChild variant="outline">
                <Link href="/login">Log in</Link>
              </Button>
            }
          />
        ) : (
          <form
            className="space-y-5 rounded-xl border bg-card p-4 shadow-xs sm:p-5"
            onSubmit={(e) => {
              e.preventDefault()
              if (canStart) void start()
            }}
          >
            <fieldset className="space-y-2">
              <legend className="text-sm font-medium">Resume</legend>
              <div role="radiogroup" aria-label="Resume" className="space-y-1.5">
                {owner && (
                  <ResumeOption on={choice === "owner"} onSelect={() => setPicked("owner")} title={`${owner.name}'s resume`} note="The sample. The interviewer asks about the work on it." />
                )}
                {mine && <ResumeOption on={choice === "upload"} onSelect={() => setPicked("upload")} title={`Your resume · ${mine.name}`} note="Read just now. Deleted when the call ends." />}
              </div>
              <div className="flex flex-wrap items-center gap-3">
                <Button type="button" variant="outline" onClick={() => file.current?.click()} disabled={reading} aria-busy={reading}>
                  {reading ? <LoaderCircle className="animate-spin" data-icon="inline-start" /> : <Upload data-icon="inline-start" />}
                  {reading ? "Reading your resume…" : mine ? "Upload a different file" : owner ? "Upload yours instead" : "Upload your resume"}
                </Button>
                {reading && <p className="text-xs text-muted-foreground">This can take up to a minute.</p>}
                <input ref={file} type="file" accept={UPLOAD_ACCEPT} className="sr-only" tabIndex={-1} aria-label="Resume file (PDF, Word or text)" onChange={(e) => void upload(e.target.files?.[0])} />
              </div>
              {uploadError && (
                <p role="alert" className="text-sm text-destructive">
                  {uploadError}
                </p>
              )}
              <p className="text-xs text-muted-foreground">{UPLOAD_NOTE}</p>
            </fieldset>

            <div className="space-y-1.5">
              <h2 className="text-sm font-medium">Round and length</h2>
              <dl className="divide-y rounded-lg border bg-muted/50 text-sm">
                <div className="flex items-baseline justify-between gap-4 px-3 py-2">
                  <dt className="text-muted-foreground">Round</dt>
                  <dd className="font-medium">Hiring manager</dd>
                </div>
                <div className="flex items-baseline justify-between gap-4 px-3 py-2">
                  <dt className="text-muted-foreground">Length</dt>
                  <dd className="font-medium">{o.minutes} minutes</dd>
                </div>
              </dl>
              <p className="text-xs text-muted-foreground">Fixed for the demo. Your level is read from the resume.</p>
            </div>

            {(noTries || refused) && (
              <p role="alert" className="rounded-lg border border-destructive/30 bg-destructive/10 px-3 py-2 text-sm">
                {refused ?? "You've used your demos for today. Create an account to try the full interview."}
              </p>
            )}

            <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
              <Button type="submit" size="lg" disabled={!canStart} className="sm:min-w-44">
                {create.isPending && <LoaderCircle className="animate-spin" data-icon="inline-start" />}
                Start the demo
              </Button>
              {o.triesLeft !== undefined && !noTries && (
                <p className="text-xs text-muted-foreground" role="status">
                  {o.triesLeft} {o.triesLeft === 1 ? "demo" : "demos"} left today
                </p>
              )}
              {noTries && (
                <Button asChild variant="outline" size="lg">
                  <Link href="/signup">Create an account</Link>
                </Button>
              )}
            </div>
          </form>
        )}

        <p className="text-sm text-muted-foreground">
          Signed-in interviews are longer and end with a written report.{" "}
          <Link href="/signup" className="font-medium text-primary hover:underline">
            Create an account
          </Link>
        </p>
      </main>
    </>
  )
}

/** One choice of resume, in the look of the round cards on the Start panel. */
function ResumeOption({ on, onSelect, title, note }: { on: boolean; onSelect: () => void; title: string; note: string }) {
  return (
    <button
      type="button"
      role="radio"
      aria-checked={on}
      onClick={onSelect}
      className={cn(
        "relative isolate flex w-full items-start gap-3 rounded-lg border bg-card px-3 py-2.5 text-left transition-colors outline-none hover:bg-muted focus-visible:ring-3 focus-visible:ring-ring/50",
        on && "border-primary bg-accent hover:bg-accent",
      )}
    >
      <span aria-hidden className={cn("mt-0.5 grid size-4 shrink-0 place-items-center rounded-full border", on ? "border-primary bg-primary text-primary-foreground" : "border-input")}>
        {on && <Check className="size-3" />}
      </span>
      <span className="min-w-0 flex-1">
        <span className="flex items-center gap-2 text-sm font-semibold">
          <FileText className="size-4 shrink-0 text-muted-foreground" aria-hidden />
          <span className="truncate">{title}</span>
        </span>
        <span className="block text-xs text-muted-foreground">{note}</span>
      </span>
    </button>
  )
}
