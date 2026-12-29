"use client"

import { startTransition, useCallback, useEffect, useRef, useState, ViewTransition } from "react"
import { Activity, AlertTriangle, ArrowLeft, Code2, MessagesSquare, NotebookPen, PenTool, WifiOff } from "lucide-react"
import { toast } from "sonner"

import { CameraButton, CameraTile } from "@/components/interview/camera-tile"
import { Captions } from "@/components/interview/captions"
import { EngineRoom } from "@/components/interview/engine-room"
import { CodeWorkspace } from "@/components/interview/code-workspace"
import { ScratchCode } from "@/components/interview/scratch-code"
import { Whiteboard } from "@/components/interview/whiteboard"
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
import { useInterviewMode, type Tool } from "@/lib/interview/mode"
import { formatClock, useCall } from "@/lib/interview/use-call"
import { cn } from "@/lib/utils"

const TOOLS: { id: Tool; label: string; icon: React.ReactNode }[] = [
  { id: "conversation", label: "Conversation", icon: <MessagesSquare /> },
  { id: "notes", label: "Notes", icon: <NotebookPen /> },
  { id: "code", label: "Code", icon: <Code2 /> },
  { id: "board", label: "Whiteboard", icon: <PenTool /> },
  { id: "engine", label: "Engine room", icon: <Activity /> },
]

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
  const mode = useInterviewMode()
  // The round decides which tool opens first. Tools that have been opened stay mounted, hidden, so the cursor, zoom and undo are exactly as left.
  const wanted: Tool = detail.round.opens === "code" ? "code" : detail.round.opens === "whiteboard" ? "board" : "conversation"
  const first: Tool = mode.tools.includes(wanted) ? wanted : mode.tools[0]
  const [tool, setTool] = useState<Tool>(first)
  const [opened, setOpened] = useState<Set<Tool>>(new Set([first]))
  const [leaving, setLeaving] = useState(false)
  const { session } = detail

  const open = (t: Tool) => {
    // A transition, so the rail's highlight slides and the interviewer moves to its new place as one object. The tool itself appears at once.
    startTransition(() => {
      setTool(t)
      setOpened((o) => new Set(o).add(t))
    })
    call.tool(t)
    if (state.suggested === t) call.dismissSuggestion()
  }
  const art = (name: string) => detail.artifacts.find((a) => a.tool === name)
  const isCodeRound = detail.session.round === "dsa" || detail.session.round === "machine_coding"

  // Quiet notices at 5 minutes and 1 minute left.
  useEffect(() => {
    if (!state.notice) return
    toast(state.notice === "five_minutes" ? "5 minutes left" : "1 minute left", { id: state.notice })
    call.dismissNotice()
  }, [state.notice, call])

  const low = state.remainingMs !== null && state.remainingMs <= (mode.demo ? 20_000 : 60_000)
  const dropped = state.status === "dropped" || state.status === "failed"
  const reconnecting = state.status === "connecting"

  return (
    <div className="flex h-dvh flex-col bg-background">
      <header className="flex h-14 shrink-0 items-center gap-3 border-b bg-card px-3 motion-safe:animate-in motion-safe:duration-(--dur-slow) motion-safe:fade-in-0 motion-safe:slide-in-from-top-2 sm:px-4">
        {/* The demo has no "leave and come back": its two minutes keep running, so End (with its confirmation) is the one way out. */}
        {!mode.demo && (
          <Tooltip>
            <TooltipTrigger asChild>
              <Button type="button" variant="ghost" size="icon" aria-label="Leave the interview" onClick={() => setLeaving(true)}>
                <ArrowLeft />
              </Button>
            </TooltipTrigger>
            <TooltipContent>Leave (the interview stays open)</TooltipContent>
          </Tooltip>
        )}
        <div className="min-w-0 flex-1">
          <h1 className="truncate text-sm font-semibold">
            {mode.demo ? "Demo interview" : roundLabel(session.round)}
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
          <AlertDescription>{mode.demo ? "The demo's two minutes keep running while we reconnect." : "Your interview is still open. The clock is paused until you are back."}</AlertDescription>
        </Alert>
      )}
      {dropped && (
        <Alert variant="destructive" className="m-3 w-auto">
          <WifiOff />
          <AlertTitle>{state.error ?? "The connection dropped"}</AlertTitle>
          <AlertDescription className="flex flex-wrap items-center gap-3">
            {mode.demo ? "The demo's two minutes keep running while you are away." : "Your interview is still open. The clock is paused while you are away."}
            <Button type="button" size="sm" variant="outline" onClick={onReconnect}>
              Reconnect
            </Button>
          </AlertDescription>
        </Alert>
      )}

      <div className="flex min-h-0 flex-1 flex-col-reverse md:flex-row">
        <nav aria-label="Tools" className="flex shrink-0 items-center justify-center gap-1 border-t bg-card p-1.5 md:w-14 md:flex-col md:justify-start md:border-t-0 md:border-r md:pt-3">
          {TOOLS.filter((t) => mode.tools.includes(t.id)).map((t) => (
            <Tooltip key={t.id}>
              <TooltipTrigger asChild>
                <Button type="button" size="icon" variant="ghost" aria-label={t.label} aria-pressed={tool === t.id} onClick={() => open(t.id)} className={cn("relative", tool === t.id && "bg-secondary text-secondary-foreground")}>
                  {tool === t.id && (
                    <ViewTransition name="rail-pick" share="pick" default="none">
                      <span aria-hidden className="absolute inset-0 rounded-md ring-1 ring-primary/40" />
                    </ViewTransition>
                  )}
                  {t.icon}
                  {state.suggested === t.id && tool !== t.id && (
                    <span aria-hidden className="absolute -top-0.5 -right-0.5 size-2.5 rounded-full bg-primary ring-2 ring-card motion-safe:animate-pulse" />
                  )}
                </Button>
              </TooltipTrigger>
              <TooltipContent side="right">{t.id === state.suggested && tool !== t.id ? `${t.label}: the interviewer suggests this` : t.label}</TooltipContent>
            </Tooltip>
          ))}
        </nav>

        {tool === "engine" && (
          <main className="min-h-0 flex-1 overflow-y-auto">
            <EngineRoom events={state.events} live />
          </main>
        )}
        {tool === "conversation" && (
          <main className="relative flex min-h-0 flex-1 flex-col items-center justify-between gap-4 overflow-hidden px-4 py-6">
            <div className="flex flex-1 flex-col items-center justify-center gap-8">
              <Presence call={call} phase={state.phase} transitionName="interviewer" />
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
        )}
        {(tool === "notes" || tool === "code" || tool === "board") && (
          <div className="flex min-h-0 flex-1 flex-col md:flex-row">
            <main className="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto p-4 sm:p-6">
              {detail.question && !isCodeRound && <QuestionCard title={detail.question.title} statement={detail.question.statement} />}
              <div className={tool === "notes" ? "min-h-0 flex-1" : "hidden"}>{opened.has("notes") && <Notes call={call} detail={detail} saved={state.saved.notes ?? 0} />}</div>
              <div className={tool === "code" ? "min-h-0 flex-1" : "hidden"}>
                {opened.has("code") &&
                  (isCodeRound ? (
                    <CodeWorkspace id={detail.session.id} call={call} initial={(art("code")?.content as { language?: string; source?: string } | undefined) ?? null} startVersion={art("code")?.version ?? 0} live={state.status === "live"} />
                  ) : (
                    <ScratchCode call={call} initial={(art("code")?.content as { language?: string; source?: string } | undefined) ?? null} startVersion={art("code")?.version ?? 0} />
                  ))}
              </div>
              <div className={tool === "board" ? "min-h-[28rem] flex-1" : "hidden"}>
                {opened.has("board") && <Whiteboard call={call} initial={art("board")?.content ?? null} startVersion={art("board")?.version ?? 0} />}
              </div>
            </main>
            <aside className="flex shrink-0 flex-col gap-4 border-t bg-card p-4 md:max-h-full md:w-80 md:overflow-y-auto md:border-t-0 md:border-l">
              <div className="flex items-center gap-4">
                <Presence call={call} phase={state.phase} size="sm" transitionName="interviewer" />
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

/** What the round asks. It is the question only: what a good answer covers stays on the server. */
function QuestionCard({ title, statement }: { title: string; statement: string }) {
  return (
    <section className="rounded-xl border bg-card p-4 shadow-xs" aria-label="The question">
      <h2 className="text-sm font-semibold">{title}</h2>
      <p className="mt-1 max-w-prose text-sm text-muted-foreground">{statement}</p>
    </section>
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
