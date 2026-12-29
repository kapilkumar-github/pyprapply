"use client"

import { useCallback, useEffect, useRef, useState } from "react"
import Link from "next/link"
import { useRouter } from "next/navigation"
import { useQueryClient } from "@tanstack/react-query"
import { ArrowLeft, LoaderCircle } from "lucide-react"

import { Live } from "@/components/interview/live"
import { Prep } from "@/components/interview/prep"
import { EmptyState } from "@/components/common/empty-state"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { ApiError } from "@/lib/api/client"
import { mintTicket, useInterview, type InterviewDetail } from "@/lib/api/interviews"
import { InterviewCall } from "@/lib/interview/call"
import { useCamera } from "@/lib/interview/camera"
import { useInterviewMode } from "@/lib/interview/mode"
import { useCall } from "@/lib/interview/use-call"

/** The interview screen: preparation, the live call, and the end. It sits outside the app shell, full screen. */
export function InterviewRoom({ id }: { id: string }) {
  const router = useRouter()
  const qc = useQueryClient()
  const mode = useInterviewMode()
  const detail = useInterview(id)
  const [call, setCall] = useState<InterviewCall | null>(null)
  const [typedOnly, setTypedOnly] = useState(false)
  const state = useCall(call)
  const camera = useCamera()
  const [rejoining, setRejoining] = useState(false)
  const tries = useRef(0)

  // Closing the page, or leaving, drops the call without ending the interview.
  useEffect(() => () => call?.close(), [call])

  const finished = state.status === "ended"
  useEffect(() => {
    if (finished) void qc.invalidateQueries({ queryKey: ["interviews"] })
  }, [finished, qc])

  const leave = useCallback(() => {
    call?.close()
    if (mode.exit) mode.exit.go()
    else router.push("/mock-interview")
  }, [call, router, mode])

  const reconnect = useCallback(async () => {
    const old = call
    if (!old) return
    const ticket = await mintTicket(id, mode.base)
    old.detach()
    setRejoining(true)
    const next = new InterviewCall(ticket.url, ticket.ticket, old.micHandle())
    setCall(next)
    await next.connect()
  }, [call, id, mode.base])

  // A dropped connection is retried twice on its own, a moment apart, before the person is asked to press Reconnect. The interview is
  // still open on the server and its clock only runs while a call is connected.
  useEffect(() => {
    if (state.status === "live") tries.current = 0
    if (state.status !== "dropped" || tries.current >= 2) return
    tries.current++
    const t = setTimeout(() => void reconnect().catch(() => {}), 1500)
    return () => clearTimeout(t)
  }, [state.status, reconnect])

  if (detail.isPending) return <Loading />
  if (detail.isError) {
    const gone = detail.error instanceof ApiError && detail.error.status === 404
    return (
      <Centered>
        <EmptyState
          icon={ArrowLeft}
          title={gone ? "Interview not found" : "Couldn't load this interview"}
          description={gone ? (mode.demo ? "A demo is deleted within an hour of its end." : "It may have been deleted.") : "Check your connection and try again."}
          action={
            gone ? (
              mode.exit ? (
                <Button type="button" variant="outline" onClick={mode.exit.go}>
                  {mode.exit.label}
                </Button>
              ) : (
                <Button asChild variant="outline">
                  <Link href="/mock-interview">Back to interviews</Link>
                </Button>
              )
            ) : (
              <Button type="button" variant="outline" onClick={() => detail.refetch()}>
                Try again
              </Button>
            )
          }
        />
      </Centered>
    )
  }

  const d = detail.data
  if (finished || d.session.status === "ended" || d.session.status === "failed") {
    return <AfterTheCall id={id} />
  }
  if (call && (state.status === "live" || state.status === "dropped" || state.status === "failed" || (state.status === "connecting" && rejoining))) {
    return <Live call={call} detail={d} typedOnly={typedOnly} camera={camera} onLeave={leave} onReconnect={reconnect} />
  }
  return (
    <Prep
      detail={d}
      camera={camera}
      onStarted={(c, typed) => {
        setCall(c)
        setTypedOnly(typed)
      }}
    />
  )
}

/**
 * The end. It waits until the server says the interview is over, so what comes next never shows a stale "still running". A signed-in
 * interview then goes to its report page; the demo shows its own end screen (it has no report).
 */
function AfterTheCall({ id }: { id: string }) {
  const router = useRouter()
  const qc = useQueryClient()
  const mode = useInterviewMode()
  const [ended, setEnded] = useState<InterviewDetail | null>(null)
  useEffect(() => {
    let live = true
    ;(async () => {
      for (let i = 0; i < 8 && live; i++) {
        await qc.invalidateQueries({ queryKey: ["interviews", id] })
        const d = qc.getQueryData<InterviewDetail>(["interviews", id])
        if (d && d.session.status !== "live" && d.session.status !== "ready") {
          if (live && mode.end) setEnded(d)
          break
        }
        await new Promise((r) => setTimeout(r, 500))
      }
      if (live && !mode.end) router.replace(`/mock-interview/${id}`)
    })()
    return () => {
      live = false
    }
  }, [id, qc, router, mode])
  return ended && mode.end ? <>{mode.end(ended)}</> : <Loading />
}

function Centered({ children }: { children: React.ReactNode }) {
  return <div className="mx-auto grid min-h-dvh w-full max-w-md place-items-center p-4">{children}</div>
}

function Loading() {
  return (
    <div className="mx-auto w-full max-w-5xl space-y-4 px-4 py-12" aria-busy="true">
      <p className="flex items-center gap-2 text-sm text-muted-foreground">
        <LoaderCircle className="size-4 animate-spin" aria-hidden /> Loading your interview…
      </p>
      <Skeleton className="h-8 w-64" />
      <Skeleton className="h-40 w-full rounded-xl" />
    </div>
  )
}
