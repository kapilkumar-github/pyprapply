"use client"

import { useCallback, useEffect, useRef, useState } from "react"
import { Activity, AlertTriangle, ArrowLeft, MessagesSquare, NotebookPen, WifiOff } from "lucide-react"
import { toast } from "sonner"

import { CameraButton, CameraTile } from "@/components/interview/camera-tile"
import { Captions } from "@/components/interview/captions"
import { EngineRoom } from "@/components/interview/engine-room"
import { Controls } from "@/components/interview/controls"
import { Presence } from "@/components/interview/presence"
import { RichTextEditor, type RichTextValue } from "@/components/editor/rich-text-editor"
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
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { roundLabel, type InterviewDetail } from "@/lib/api/interviews"
import type { InterviewCall } from "@/lib/interview/call"
import type { Camera } from "@/lib/interview/camera"
import { formatClock, useCall } from "@/lib/interview/use-call"
import { cn } from "@/lib/utils"

type Tool = "conversation" | "notes" | "engine"

/** The call itself: the interviewer, captions, the clock, a notes tool, and the controls. */
export function Live({
  call,
  detail,
  typedOnly,
  camera,
  onLeave,
  onReconnect,
}: {
  call: InterviewCall
  detail: InterviewDetail
  typedOnly: boolean
  camera: Camera
  onLeave: () => void
  onReconnect: () => void
}) {
  const state = useCall(call)
  const [tool, setTool] = useState<Tool>("conversation")
  const [leaving, setLeaving] = useState(false)
  const { session } = detail

  const open = (t: Tool) => {
    setTool(t)
    call.tool(t)
  }

  // Quiet notices at 5 minutes and 1 minute left.
  useEffect(() => {
    if (!state.notice) return
    toast(state.notice === "five_minutes" ? "5 minutes left" : "1 minute left", { id: state.notice })
    call.dismissNotice()
  }, [state.notice, call])

  const low = state.remainingMs !== null && state.remainingMs <= 60_000
  const dropped = state.status === "dropped" || state.status === "failed"
  const reconnecting = state.status === "connecting"

  return (
    <div className="flex h-dvh flex-col bg-background">
      <header className="flex h-14 shrink-0 items-center gap-3 border-b bg-card px-3 sm:px-4">
        <Tooltip>
          <TooltipTrigger asChild>
            <Button type="button" variant="ghost" size="icon" aria-label="Leave the interview" onClick={() => setLeaving(true)}>
              <ArrowLeft />
            </Button>
          </TooltipTrigger>
          <TooltipContent>Leave (the interview stays open)</TooltipContent>
        </Tooltip>
        <div className="min-w-0 flex-1">
          <h1 className="truncate text-sm font-semibold">
            {roundLabel(session.round)}
            <span className="font-normal text-muted-foreground"> · {session.minutes} min</span>
          </h1>
        </div>
        <p className={cn("text-sm font-semibold tabular-nums", low && "text-warning")} aria-label={`Time left ${formatClock(state.remainingMs)}`} role="timer">
          {formatClock(state.remainingMs)}
        </p>
      </header>

      {reconnecting && (
        <Alert className="m-3 w-auto">
          <WifiOff />
          <AlertTitle>Reconnecting…</AlertTitle>
          <AlertDescription>Your interview is still open. The clock is paused until you are back.</AlertDescription>
        </Alert>
      )}
      {dropped && (
        <Alert variant="destructive" className="m-3 w-auto">
          <WifiOff />
          <AlertTitle>{state.error ?? "The connection dropped"}</AlertTitle>
          <AlertDescription className="flex flex-wrap items-center gap-3">
            Your interview is still open. The clock is paused while you are away.
            <Button type="button" size="sm" variant="outline" onClick={onReconnect}>
              Reconnect
            </Button>
          </AlertDescription>
        </Alert>
      )}

      <div className="flex min-h-0 flex-1 flex-col-reverse md:flex-row">
        <nav aria-label="Tools" className="flex shrink-0 items-center justify-center gap-1 border-t bg-card p-1.5 md:w-14 md:flex-col md:justify-start md:border-t-0 md:border-r md:pt-3">
          {(
            [
              { id: "conversation", label: "Conversation", icon: <MessagesSquare /> },
              { id: "notes", label: "Notes", icon: <NotebookPen /> },
              { id: "engine", label: "Engine room", icon: <Activity /> },
            ] as const
          ).map((t) => (
            <Tooltip key={t.id}>
              <TooltipTrigger asChild>
                <Button type="button" size="icon" variant={tool === t.id ? "secondary" : "ghost"} aria-label={t.label} aria-pressed={tool === t.id} onClick={() => open(t.id)}>
                  {t.icon}
                </Button>
              </TooltipTrigger>
              <TooltipContent side="right">{t.label}</TooltipContent>
            </Tooltip>
          ))}
        </nav>

        {tool === "engine" ? (
          <main className="min-h-0 flex-1 overflow-y-auto">
            <EngineRoom events={state.events} live />
          </main>
        ) : tool === "conversation" ? (
          <main className="relative flex min-h-0 flex-1 flex-col items-center justify-between gap-4 overflow-hidden px-4 py-6">
            <div className="flex flex-1 flex-col items-center justify-center gap-8">
              <Presence call={call} phase={state.phase} />
              <Captions lines={state.lines} className="max-h-[28vh] w-full max-w-2xl" />
            </div>
            <div className="w-full max-w-2xl space-y-3">
              <ErrorLine state={state} call={call} />
              <Controls call={call} state={state} typedOnly={typedOnly} />
              <div className="flex justify-center">
                <CameraButton camera={camera} size="sm" />
              </div>
            </div>
            <CameraTile camera={camera} className="absolute right-4 bottom-28 z-10 md:bottom-6" />
          </main>
        ) : (
          <div className="flex min-h-0 flex-1 flex-col md:flex-row">
            <main className="min-h-0 flex-1 overflow-y-auto p-4 sm:p-6">
              <Notes call={call} detail={detail} saved={state.saved.notes ?? 0} />
            </main>
            <aside className="flex shrink-0 flex-col gap-4 border-t bg-card p-4 md:w-80 md:border-t-0 md:border-l">
              <div className="flex items-center gap-4">
                <Presence call={call} phase={state.phase} size="sm" />
              </div>
              <Captions lines={state.lines} compact className="min-h-0 flex-1" />
              <ErrorLine state={state} call={call} />
              <Controls call={call} state={state} typedOnly={typedOnly} />
            </aside>
          </div>
        )}
      </div>

      <AlertDialog open={leaving} onOpenChange={setLeaving}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Leave the interview?</AlertDialogTitle>
            <AlertDialogDescription>It stays open. Come back from Mock interview to resume. The clock pauses while you are away.</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Stay</AlertDialogCancel>
            <AlertDialogAction onClick={onLeave}>Leave</AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}

function ErrorLine({ state, call }: { state: ReturnType<typeof useCall>; call: InterviewCall }) {
  if (!state.error || state.status !== "live") return null
  return (
    <p role="alert" className="mb-3 flex items-start gap-2 rounded-lg border border-destructive/30 bg-destructive/10 px-3 py-2 text-sm">
      <AlertTriangle className="mt-0.5 size-4 shrink-0 text-destructive" aria-hidden />
      <span className="flex-1">{state.error}</span>
      <button type="button" className="text-xs font-semibold underline" onClick={call.clearError}>
        Dismiss
      </button>
    </p>
  )
}

/** Notes the interviewer can see. Saved to the server as you type, one second and a half after the last change. */
function Notes({ call, detail, saved }: { call: InterviewCall; detail: InterviewDetail; saved: number }) {
  const existing = detail.artifacts.find((a) => a.tool === "notes")
  const version = useRef(existing?.version ?? 0)
  const pending = useRef<RichTextValue | null>(null)
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null)

  const flush = useCallback(() => {
    if (timer.current) clearTimeout(timer.current)
    timer.current = null
    if (pending.current) {
      version.current += 1
      call.saveArtifact("notes", version.current, pending.current)
      pending.current = null
    }
  }, [call])

  useEffect(() => flush, [flush]) // leaving the tool saves what is waiting

  const change = (value: RichTextValue) => {
    pending.current = value
    if (timer.current) clearTimeout(timer.current)
    timer.current = setTimeout(flush, 1500)
  }

  return (
    <div className="mx-auto max-w-3xl space-y-2">
      <div className="flex items-center justify-between">
        <h2 className="text-sm font-semibold">Notes</h2>
        <p className="text-xs text-muted-foreground" role="status">
          {saved > 0 ? "Saved" : "Saved as you type"}
        </p>
      </div>
      <RichTextEditor
        value={(existing?.content as RichTextValue | undefined) ?? null}
        onChange={change}
        placeholder="Write what you want the interviewer to see: a plan, a list, numbers."
        aria-label="Interview notes"
        minHeight="50vh"
      />
    </div>
  )
}
