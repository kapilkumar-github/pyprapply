"use client"

import { useEffect, useLayoutEffect, useRef, useState } from "react"
import { MessagesSquare, NotebookPen, Activity } from "lucide-react"

import { Captions } from "@/components/interview/captions"
import { Controls } from "@/components/interview/controls"
import { Presence } from "@/components/interview/presence"
import { Button } from "@/components/ui/button"
import type { CallState } from "@/lib/interview/call"

const STEPS = [
  { id: "presence", title: "Your interviewer", body: "It listens, thinks and speaks. The word under it always says which, and it moves with the real sound of its voice." },
  { id: "captions", title: "Captions", body: "Everything said by either of you appears here as it happens, so you can follow even with the sound off." },
  { id: "tools", title: "Tools", body: "Switch between the conversation and your notes at any time. The engine room shows what the system is doing." },
  { id: "controls", title: "Your controls", body: "“I'm done” makes the interviewer answer at once. “Give me a moment” makes it wait. You can also type, mute, or end the interview." },
  { id: "timer", title: "The clock", body: "It starts only when you press Start, and shows the time left. Nothing you do on this tour is counted." },
] as const

const idle: CallState = {
  status: "idle", phase: "listening", queuePosition: 0, lines: [], remainingMs: null, limitMs: 0, error: null, muted: false, notice: null, endReason: null, saved: {}, suggested: null, events: [],
}

/**
 * A short walk over a copy of the real call screen, with sample captions. It uses the real components, so what the person sees is what
 * they will get, and nothing on it is connected to anything or counted. Skip is always there, and Escape closes it.
 */
export function Tour({ round, minutes, onClose }: { round: string; minutes: number; onClose: () => void }) {
  const [i, setI] = useState(0)
  const [box, setBox] = useState<DOMRect | null>(null)
  const card = useRef<HTMLDivElement>(null)
  const step = STEPS[i]

  useLayoutEffect(() => {
    const place = () => setBox(document.querySelector(`[data-tour="${step.id}"]`)?.getBoundingClientRect() ?? null)
    place()
    window.addEventListener("resize", place)
    return () => window.removeEventListener("resize", place)
  }, [step.id])

  useEffect(() => {
    card.current?.focus()
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose()
      if (e.key === "ArrowRight") setI((n) => Math.min(STEPS.length - 1, n + 1))
      if (e.key === "ArrowLeft") setI((n) => Math.max(0, n - 1))
    }
    window.addEventListener("keydown", onKey)
    return () => window.removeEventListener("keydown", onKey)
  }, [onClose])

  const last = i === STEPS.length - 1
  // The card sits under the highlighted part, or above it when there is no room below.
  // Beside it when there is room (so the sample captions stay readable), else under it, else above it.
  const beside = box ? box.right + 16 + 320 < window.innerWidth : false
  const below = box ? box.bottom + 16 + 190 < window.innerHeight : true
  const style: React.CSSProperties = !box
    ? { top: 80, left: 12 }
    : beside
      ? { top: Math.max(72, Math.min(box.top, window.innerHeight - 230)), left: box.right + 16 }
      : { top: below ? box.bottom + 16 : undefined, bottom: below ? undefined : window.innerHeight - box.top + 16, left: Math.max(12, Math.min(box.left, window.innerWidth - 340)) }

  return (
    <div className="fixed inset-0 z-50 flex flex-col bg-background" role="dialog" aria-modal="true" aria-label="Tour of the interview screen">
      <header className="flex h-14 shrink-0 items-center gap-3 border-b bg-card px-4">
        <p className="min-w-0 flex-1 truncate text-sm font-semibold">
          {round}<span className="font-normal text-muted-foreground"> · {minutes} min</span>
        </p>
        <p data-tour="timer" className="rounded-md px-1.5 text-sm font-semibold tabular-nums">
          {String(minutes).padStart(2, "0")}:00
        </p>
      </header>
      <div className="flex min-h-0 flex-1 flex-col-reverse md:flex-row" aria-hidden>
        <nav data-tour="tools" className="flex shrink-0 items-center justify-center gap-1 border-t bg-card p-1.5 md:w-14 md:flex-col md:justify-start md:border-t-0 md:border-r md:pt-3">
          <Button type="button" size="icon" variant="secondary" tabIndex={-1}><MessagesSquare /></Button>
          <Button type="button" size="icon" variant="ghost" tabIndex={-1}><NotebookPen /></Button>
          <Button type="button" size="icon" variant="ghost" tabIndex={-1}><Activity /></Button>
        </nav>
        <main className="flex min-h-0 flex-1 flex-col items-center justify-between gap-4 overflow-hidden px-4 py-6">
          <div className="flex flex-1 flex-col items-center justify-center gap-8">
            <div data-tour="presence" className="rounded-2xl p-3"><Presence call={null} phase="speaking" size="lg" /></div>
            <div data-tour="captions" className="w-full max-w-2xl rounded-xl p-3">
              <Captions
                className="w-full"
                lines={[
                  { key: "i1", role: "interviewer", text: "Tell me about a project you led, and what you personally decided.", final: true },
                  { key: "c1", role: "candidate", text: "I led the move of our payments core to services, and I owned the rollout plan.", final: true },
                ]}
              />
            </div>
          </div>
          <div data-tour="controls" className="w-full max-w-2xl rounded-xl p-3">
            <Controls call={null} state={idle} typedOnly={false} />
          </div>
        </main>
      </div>

      {box && <div className="pointer-events-none fixed rounded-xl ring-2 ring-primary ring-offset-2 ring-offset-background transition-all duration-(--dur-base) ease-(--ease-move) motion-reduce:transition-none" style={{ top: box.top - 4, left: box.left - 4, width: box.width + 8, height: box.height + 8 }} />}
      <div ref={card} tabIndex={-1} style={style} className="fixed z-10 w-80 space-y-3 rounded-xl border bg-popover p-4 text-popover-foreground shadow-lg outline-none" role="group" aria-live="polite">
        <p className="text-xs text-muted-foreground">Step {i + 1} of {STEPS.length}</p>
        <h2 className="text-sm font-bold">{step.title}</h2>
        <p className="text-sm text-muted-foreground">{step.body}</p>
        <div className="flex items-center justify-between gap-2">
          <Button type="button" variant="ghost" size="sm" onClick={onClose}>Skip tour</Button>
          <div className="flex gap-2">
            <Button type="button" variant="outline" size="sm" disabled={i === 0} onClick={() => setI(i - 1)}>Back</Button>
            <Button type="button" size="sm" onClick={() => (last ? onClose() : setI(i + 1))}>{last ? "Done" : "Next"}</Button>
          </div>
        </div>
      </div>
    </div>
  )
}
