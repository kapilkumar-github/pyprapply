"use client"

import { startTransition, useEffect, useRef, useState, ViewTransition } from "react"
import { useRouter } from "next/navigation"
import { ArrowLeft, Headphones, LoaderCircle, Map as MapIcon, Mic, ShieldCheck } from "lucide-react"
import { toast } from "sonner"

import { CameraButton, CameraTile, CAMERA_NOTE } from "@/components/interview/camera-tile"
import { Tour } from "@/components/interview/tour"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { ApiError, errorMessage } from "@/lib/api/client"
import { levelLabel, mintTicket, roundLabel, useInterviews, type InterviewDetail } from "@/lib/api/interviews"
import type { Camera } from "@/lib/interview/camera"
import { InterviewCall } from "@/lib/interview/call"
import { micErrorMessage, openMic, openSilent, type Mic as MicHandle } from "@/lib/interview/mic"

/** Resolves when the interviewer's first word from the server says the call is live; rejects if it fails or takes too long. */
function untilLive(call: InterviewCall): Promise<void> {
  return new Promise((resolve, reject) => {
    const timer = setTimeout(() => done(new Error("The interviewer took too long to answer. Try again.")), 15_000)
    const check = () => {
      const st = call.getState()
      if (st.status === "live") done()
      else if (st.status === "failed" || st.status === "dropped") done(new Error(st.error ?? "Couldn't reach the interviewer. Try again."))
    }
    const off = call.subscribe(check)
    function done(err?: Error) {
      clearTimeout(timer)
      off()
      if (err) reject(err)
      else resolve()
    }
    check()
  })
}

/**
 * Before the clock: what will happen, a microphone check, and the Start button. Nothing here uses interview time. The interview can be left and
 * started later.
 */
export function Prep({ detail, camera, onStarted }: { detail: InterviewDetail; camera: Camera; onStarted: (call: InterviewCall, typedOnly: boolean) => void }) {
  const router = useRouter()
  const { session, round } = detail
  const [mic, setMic] = useState<MicHandle | null>(null)
  const [micError, setMicError] = useState<string | null>(null)
  const [refused, setRefused] = useState<string | null>(null)
  // The tour opens by itself once, for someone who has never finished an interview. It can always be opened again.
  const past = useInterviews()
  const [tourSeen, setTourSeen] = useState(() => typeof window !== "undefined" && window.localStorage.getItem("pypr.interview.tour") === "1")
  const [tourOpen, setTourOpen] = useState(false)
  const showTour = tourOpen || (!!past.data && !past.data.some((i) => i.status === "ended") && !tourSeen)
  const closeTour = () => {
    window.localStorage.setItem("pypr.interview.tour", "1")
    setTourSeen(true)
    setTourOpen(false)
  }
  const [typedOnly, setTypedOnly] = useState(false)
  const [starting, setStarting] = useState(false)
  const [asking, setAsking] = useState(false)
  const bar = useRef<HTMLDivElement>(null)
  const micRef = useRef<MicHandle | null>(null)
  const handedOver = useRef(false)

  useEffect(() => {
    micRef.current = mic
  }, [mic])
  // A microphone that was opened for the check is closed when the person leaves this screen, unless the call took it over.
  useEffect(
    () => () => {
      if (!handedOver.current) micRef.current?.stop()
    },
    [],
  )

  useEffect(() => {
    if (!mic) return
    let raf = 0
    const tick = () => {
      if (bar.current) bar.current.style.transform = `scaleX(${mic.level().toFixed(2)})`
      raf = requestAnimationFrame(tick)
    }
    raf = requestAnimationFrame(tick)
    return () => cancelAnimationFrame(raf)
  }, [mic])

  const allow = async () => {
    setAsking(true)
    setMicError(null)
    try {
      setMic(await openMic())
      setTypedOnly(false)
    } catch (err) {
      setMicError(micErrorMessage(err))
    } finally {
      setAsking(false)
    }
  }

  const ready = session.planReady && (!!mic || typedOnly)

  const start = async () => {
    setStarting(true)
    let call: InterviewCall | undefined
    try {
      const handle = mic ?? openSilent()
      const ticket = await mintTicket(session.id)
      const c = new InterviewCall(ticket.url, ticket.ticket, handle)
      call = c
      handedOver.current = true
      await c.connect()
      // The call screen opens once the interviewer is really there, and as a transition: the small shape beside the title becomes the
      // interviewer. (A screen that opens before the call is live can't be animated into, because its content arrives outside a transition.)
      await untilLive(c)
      startTransition(() => onStarted(c, !mic))
    } catch (err) {
      handedOver.current = false
      setStarting(false)
      call?.detach() // keeps the microphone for another try
      const message = errorMessage(err) ?? "Couldn't start the interview. Try again."
      // Not enough credits, or the day's interviews are full: say so on the screen, where it can be read.
      if (err instanceof ApiError && (err.code === "insufficient_credits" || err.code === "interviews_full")) setRefused(message)
      else toast.error(message)
    }
  }

  const parts = round.parts ?? []
  const resumed = session.status === "live"

  return (
    <div className="mx-auto grid w-full max-w-5xl gap-8 px-4 py-8 lg:grid-cols-[1fr_22rem] lg:py-12">
      <section className="space-y-6">
        <div className="flex items-center gap-4">
          <ViewTransition name="interviewer" share="carry" default="none">
            <span aria-hidden className="grid size-12 shrink-0 place-items-center rounded-full border border-primary/25">
              <span className="size-6 rounded-full bg-primary shadow-md shadow-primary/25" />
            </span>
          </ViewTransition>
          <div className="space-y-1">
            <h1 className="text-2xl font-bold tracking-tight">{roundLabel(session.round)} interview</h1>
            <p className="text-sm text-muted-foreground">
              {round.interviewer}. {session.minutes} minutes, {levelLabel(session.level).toLowerCase()} level{session.company ? `, in the style of ${session.company}` : ""}.
            </p>
          </div>
        </div>

        <div className="space-y-2">
          <h2 className="text-sm font-semibold">What it covers</h2>
          <ol className="divide-y rounded-xl border bg-card shadow-xs">
            {parts.map((p) => (
              <li key={p.name} className="flex items-center justify-between gap-3 px-4 py-2.5 text-sm">
                <span>{p.name}</span>
                <span className="text-xs text-muted-foreground tabular-nums">{p.minutes} min</span>
              </li>
            ))}
          </ol>
        </div>

        <div className="space-y-2">
          <h2 className="text-sm font-semibold">How it works</h2>
          <ul className="list-disc space-y-1.5 pl-5 text-sm text-muted-foreground marker:text-border">
            <li>Speak naturally. When you stop, the interviewer waits a moment and then replies. Press &ldquo;I&apos;m done&rdquo; to answer at once.</li>
            <li>Need time to think? Press &ldquo;Give me a moment&rdquo; and it will wait.</li>
            <li>Keep notes in the notes tool. The interviewer sees them and your answers, not your screen.</li>
            <li>Talk over the interviewer any time to interrupt. It stops and listens.</li>
            <li>When the time is up, the interviewer says goodbye and the interview closes.</li>
          </ul>
        </div>
      </section>

      <aside className="space-y-4 lg:pt-1">
        <div className="space-y-4 rounded-xl border bg-card p-4 shadow-xs">
          <h2 className="text-sm font-semibold">Get ready</h2>

          {!session.planReady ? (
            <div className="space-y-2" aria-busy="true">
              <p className="flex items-center gap-2 text-sm text-muted-foreground">
                <LoaderCircle className="size-4 animate-spin" aria-hidden /> Preparing your questions…
              </p>
              <Skeleton className="h-2 w-full" />
            </div>
          ) : (
            <p className="text-sm text-muted-foreground">Your questions are ready.</p>
          )}

          <div className="space-y-2">
            {mic ? (
              <>
                <p className="flex items-center gap-2 text-sm font-medium">
                  <Mic className="size-4 text-success" aria-hidden /> Microphone on. Say something.
                </p>
                <div aria-hidden className="h-2 overflow-hidden rounded-full bg-muted">
                  <div ref={bar} className="h-full origin-left rounded-full bg-primary transition-transform duration-75" style={{ transform: "scaleX(0)" }} />
                </div>
              </>
            ) : typedOnly ? (
              <p className="text-sm text-muted-foreground">You will type your answers. The interviewer still speaks.</p>
            ) : (
              <Button type="button" variant="outline" className="w-full" onClick={allow} disabled={asking}>
                {asking ? <LoaderCircle className="animate-spin" data-icon="inline-start" /> : <Mic data-icon="inline-start" />}
                Allow microphone
              </Button>
            )}
            {micError && (
              <Alert variant="destructive">
                <AlertTitle>Microphone problem</AlertTitle>
                <AlertDescription>{micError}</AlertDescription>
              </Alert>
            )}
            {!mic && (
              <button type="button" className="text-xs font-medium text-primary hover:underline" onClick={() => setTypedOnly((v) => !v)}>
                {typedOnly ? "Use my microphone instead" : "Answer by typing instead"}
              </button>
            )}
          </div>

          <div className="space-y-1.5">
            <CameraButton camera={camera} size="sm" />
            <p className="text-xs text-muted-foreground">{CAMERA_NOTE}</p>
          </div>

          <p className="flex items-start gap-2 text-xs text-muted-foreground">
            <Headphones className="mt-0.5 size-3.5 shrink-0" aria-hidden /> Headphones stop the interviewer from hearing itself.
          </p>

          <p className="flex items-start gap-2 text-xs text-muted-foreground">
            <ShieldCheck className="mt-0.5 size-3.5 shrink-0" aria-hidden />
            <span>
              Your voice is processed on our server and isn&apos;t stored. The text of your answers, your notes, and parts of your resume and the job description go to an AI provider through OpenRouter. The
              transcript and your notes are saved to your account until you delete them.
            </span>
          </p>

          {refused && (
            <Alert variant="destructive" role="alert">
              <AlertTitle>The interview can&apos;t start</AlertTitle>
              <AlertDescription>{refused}</AlertDescription>
            </Alert>
          )}

          <Button type="button" className="w-full" size="lg" onClick={start} disabled={!ready || starting}>
            {starting && <LoaderCircle className="animate-spin" data-icon="inline-start" />}
            {resumed ? "Resume interview" : "Start interview"}
          </Button>
          <p className="text-center text-xs text-muted-foreground">
            {resumed ? "The clock continues from where you left off." : `The ${session.minutes}-minute clock starts when you press Start.`}
          </p>
        </div>
        <Button type="button" variant="ghost" size="sm" onClick={() => setTourOpen(true)}>
          <MapIcon data-icon="inline-start" />
          Take a 30-second tour
        </Button>
        <Button type="button" variant="ghost" size="sm" onClick={() => router.push("/mock-interview")}>
          <ArrowLeft data-icon="inline-start" />
          Back to interviews
        </Button>
      </aside>
      {showTour && <Tour round={roundLabel(session.round)} minutes={session.minutes} onClose={closeTour} />}
      <CameraTile camera={camera} className="fixed right-4 bottom-4 z-10" />
    </div>
  )
}
