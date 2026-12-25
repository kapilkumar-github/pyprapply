"use client"

import { startTransition, useMemo, useState, ViewTransition } from "react"
import { useRouter } from "next/navigation"
import { Check, Clock, LoaderCircle } from "lucide-react"
import { toast } from "sonner"

import { UploadResumeButton } from "@/components/resume/upload-resume-button"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Field, FieldDescription, FieldError, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Sheet, SheetContent, SheetDescription, SheetFooter, SheetHeader, SheetTitle } from "@/components/ui/sheet"
import { Skeleton } from "@/components/ui/skeleton"
import { Textarea } from "@/components/ui/textarea"
import { Segmented } from "@/components/common/segmented"
import { errorMessage, fieldErrors } from "@/lib/api/client"
import {
  levelLabel,
  useCredits,
  useInterviewOptions,
  useStartInterview,
  type Level,
  type RoundKey,
} from "@/lib/api/interviews"
import { useResumes } from "@/lib/api/resumes"
import { cn } from "@/lib/utils"

const DETECTED = "detected"

/**
 * The panel behind "Start interview": choose a resume, optionally a job description and company, a round and its length.
 * Starting creates the interview and opens its screen; nothing counts as interview time until Start is pressed there.
 */
export function StartInterviewPanel({
  open,
  onOpenChange,
  resumeId,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  /** Resume to select when the panel opens, for the button on a resume card. */
  resumeId?: string
}) {
  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent className="w-full gap-0 sm:max-w-[30rem]">
        {/* The form mounts when the panel opens, so it always starts clean. */}
        <StartForm onClose={() => onOpenChange(false)} presetResume={resumeId} />
      </SheetContent>
    </Sheet>
  )
}

function StartForm({ onClose, presetResume }: { onClose: () => void; presetResume?: string }) {
  const router = useRouter()
  const resumes = useResumes()
  const start = useStartInterview()

  const [pickedResume, setPickedResume] = useState("")
  const [jobDescription, setJobDescription] = useState("")
  const [company, setCompany] = useState("")
  const [round, setRound] = useState<RoundKey | "">("")
  const [minutes, setMinutes] = useState(0)
  const [level, setLevel] = useState<Level | typeof DETECTED>(DETECTED)

  // Latest resume first (the API orders them that way). A preset wins; otherwise the first one.
  const list = resumes.data ?? []
  const selected = pickedResume || presetResume || list[0]?.id || ""
  const options = useInterviewOptions(selected)
  const credits = useCredits()

  const rounds = options.data?.rounds ?? []
  const current = rounds.find((r) => r.key === round) ?? rounds.find((r) => r.available)

  // Credits: a length that costs more than is left stays visible but can't be picked, and says why. If none fits but a few minutes are
  // left, the shortest one starts with what is left. Under 3 minutes, nothing can start.
  const balance = credits.data?.enabled ? credits.data.balance : undefined
  const fit = balance ? balance.minutes : Infinity
  const lengths = current?.lengths ?? []
  const fitting = lengths.filter((m) => m <= fit)
  const partial = !!balance && fitting.length === 0 && fit >= 3
  const blocked = !!balance && fit < 3
  const usable = partial ? [lengths[0]] : fitting
  const wanted = minutes && lengths.includes(minutes) ? minutes : (current?.recommended ?? 0)
  const chosenMinutes = usable.includes(wanted) ? wanted : (usable.includes(current?.recommended ?? 0) ? (current?.recommended ?? 0) : (usable[usable.length - 1] ?? 0))
  const renews = balance ? new Date(balance.renewsOn).toLocaleDateString(undefined, { day: "numeric", month: "long" }) : ""

  const errors = fieldErrors(start.error)
  const detected = options.data?.detectedLevel
  const canStart = !!selected && !!current?.available && chosenMinutes > 0 && !blocked && !start.isPending

  const levelOptions = useMemo(() => options.data?.levels ?? [], [options.data])

  const submit = async () => {
    if (!current) return
    try {
      const created = await start.mutateAsync({
        resumeId: selected,
        round: current.key,
        minutes: chosenMinutes,
        level: level === DETECTED ? undefined : level,
        jobDescription: jobDescription.trim() || undefined,
        company: company.trim() || undefined,
      })
      onClose()
      router.push(`/interview/${created.id}`)
    } catch (err) {
      const message = errorMessage(err)
      if (message) toast.error(message)
    }
  }

  return (
    <>
        <SheetHeader className="border-b">
          <SheetTitle>Start an interview</SheetTitle>
          <SheetDescription>Pick what to practise. Nothing is timed until you press Start on the next screen.</SheetDescription>
        </SheetHeader>

        <div className="min-h-0 flex-1 space-y-5 overflow-y-auto p-4">
          <Field data-invalid={errors.resumeId ? true : undefined}>
            <div className="flex items-center justify-between gap-2">
              <FieldLabel htmlFor="interview-resume">Resume</FieldLabel>
              <UploadResumeButton variant="outline" onImported={(r) => setPickedResume(r.id)} />
            </div>
            {resumes.isPending ? (
              <Skeleton className="h-9 w-full" />
            ) : resumes.isError ? (
              <p role="alert" className="text-sm text-destructive">
                Couldn&apos;t load your resumes.{" "}
                <button type="button" className="font-semibold underline" onClick={() => resumes.refetch()}>
                  Try again
                </button>
              </p>
            ) : list.length === 0 ? (
              <p className="text-sm text-muted-foreground">You have no resumes yet. Upload one, or build one in Resumes first.</p>
            ) : (
              <Select value={selected} onValueChange={setPickedResume}>
                <SelectTrigger id="interview-resume" className="w-full">
                  <SelectValue placeholder="Choose a resume" />
                </SelectTrigger>
                <SelectContent>
                  {list.map((r) => (
                    <SelectItem key={r.id} value={r.id}>
                      {r.title}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            )}
            {errors.resumeId && <FieldError>{errors.resumeId}</FieldError>}
          </Field>

          <fieldset className="space-y-2">
            <legend className="text-sm font-medium">Round</legend>
            {options.isPending ? (
              <div className="space-y-2">
                {[0, 1, 2].map((i) => (
                  <Skeleton key={i} className="h-14 w-full rounded-lg" />
                ))}
              </div>
            ) : options.isError ? (
              <p role="alert" className="text-sm text-destructive">
                Couldn&apos;t load the rounds.{" "}
                <button type="button" className="font-semibold underline" onClick={() => options.refetch()}>
                  Try again
                </button>
              </p>
            ) : (
              <div role="radiogroup" aria-label="Round" className="space-y-1.5">
                {rounds.map((r) => {
                  const on = current?.key === r.key
                  return (
                    <button
                      key={r.key}
                      type="button"
                      role="radio"
                      aria-checked={on}
                      disabled={!r.available}
                      onClick={() => {
                        // A transition: the highlight slides from the old card to the new one while the length and level update in place.
                        startTransition(() => {
                          setRound(r.key)
                          setMinutes(0)
                        })
                      }}
                      className={cn(
                        "relative isolate flex w-full items-start gap-3 rounded-lg border bg-card px-3 py-2.5 text-left transition-colors outline-none hover:bg-muted focus-visible:ring-3 focus-visible:ring-ring/50 disabled:cursor-not-allowed disabled:opacity-55 disabled:hover:bg-card",
                        on && "border-transparent bg-accent hover:bg-accent",
                      )}
                    >
                      {on && (
                        <ViewTransition name="round-pick" share="pick" default="none">
                          <span aria-hidden className="absolute -inset-px rounded-lg border border-primary" />
                        </ViewTransition>
                      )}
                      <span
                        aria-hidden
                        className={cn("mt-0.5 grid size-4 shrink-0 place-items-center rounded-full border", on ? "border-primary bg-primary text-primary-foreground" : "border-input")}
                      >
                        {on && <Check className="size-3" />}
                      </span>
                      <span className="min-w-0 flex-1">
                        <span className="flex items-center gap-2 text-sm font-semibold">
                          {r.name}
                          {!r.available && (
                            <Badge variant="secondary" className="text-[10px]">
                              Soon
                            </Badge>
                          )}
                        </span>
                        <span className="block text-xs text-muted-foreground">{r.summary}</span>
                      </span>
                    </button>
                  )
                })}
              </div>
            )}
          </fieldset>

          {current?.available && (
            <div className="space-y-2">
              <div className="flex items-center justify-between gap-3">
                <span id="interview-length" className="text-sm font-medium">
                  Length
                </span>
                <Segmented
                  label="Length"
                  value={String(chosenMinutes)}
                  onChange={(v) => setMinutes(Number(v))}
                  options={current.lengths.map((m) => ({
                    id: String(m),
                    name: `${m} min${m === current.recommended && usable.includes(m) ? " · Recommended" : ""}`,
                    disabled: !usable.includes(m),
                    hint: usable.includes(m) ? undefined : `Needs ${m} credits, you have ${Math.min(balance?.credits ?? 0, balance?.dailyLeft ?? 0)}`,
                  }))}
                />
              </div>
              {balance && (
                <p className={blocked ? "text-xs text-destructive" : "text-xs text-muted-foreground"} role={blocked ? "alert" : undefined}>
                  {blocked
                    ? balance.dailyLeft < Math.min(3, balance.credits)
                      ? `You have reached today's limit of ${balance.dailyMax} credits. It frees up again tomorrow.`
                      : `You have ${balance.credits} credits left this month. They renew on ${renews}.`
                    : partial
                      ? `You have ${fit} minutes left, so this interview runs ${fit} minutes.`
                      : `${balance.credits} credits left this month, renewing on ${renews}. This interview costs up to ${chosenMinutes}.`}
                </p>
              )}
              {current.parts && current.parts.length > 0 && chosenMinutes === current.recommended && (
                <p className="text-xs text-muted-foreground">
                  <Clock className="mr-1 inline size-3.5 align-text-bottom" />
                  Covers {current.parts.map((p) => p.name.toLowerCase()).join(", ")}.
                </p>
              )}
            </div>
          )}

          <Field>
            <FieldLabel htmlFor="interview-level">Level</FieldLabel>
            <Select value={level} onValueChange={(v) => setLevel(v as Level | typeof DETECTED)}>
              <SelectTrigger id="interview-level" className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={DETECTED}>{detected ? `${levelLabel(detected)} (from your resume)` : "From your resume"}</SelectItem>
                {levelOptions.map((l) => (
                  <SelectItem key={l} value={l}>
                    {levelLabel(l)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <FieldDescription>
              Sets how hard the questions are.
              {options.data?.years ? ` Your dated roles add up to about ${options.data.years} years.` : ""}
            </FieldDescription>
          </Field>

          <Field data-invalid={errors.company ? true : undefined}>
            <FieldLabel htmlFor="interview-company">Company (optional)</FieldLabel>
            <Input id="interview-company" value={company} maxLength={100} onChange={(e) => setCompany(e.target.value)} placeholder="Preparing for a specific company?" />
            {errors.company && <FieldError>{errors.company}</FieldError>}
          </Field>

          <Field data-invalid={errors.jobDescription ? true : undefined}>
            <FieldLabel htmlFor="interview-jd">Job description (optional)</FieldLabel>
            <Textarea
              id="interview-jd"
              value={jobDescription}
              onChange={(e) => setJobDescription(e.target.value)}
              rows={5}
              placeholder="Paste the posting. Without one, the interview uses a general role for your level."
              className="max-h-56"
            />
            <FieldDescription>{jobDescription.length.toLocaleString()} of 20,000 characters</FieldDescription>
            {errors.jobDescription && <FieldError>{errors.jobDescription}</FieldError>}
          </Field>
        </div>

        <SheetFooter className="border-t sm:flex-row sm:justify-end">
          <Button type="button" variant="outline" onClick={onClose}>
            Cancel
          </Button>
          <Button type="button" onClick={submit} disabled={!canStart}>
            {start.isPending && <LoaderCircle className="animate-spin" data-icon="inline-start" />}
            Start interview
          </Button>
        </SheetFooter>
    </>
  )
}
