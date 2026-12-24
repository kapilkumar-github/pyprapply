"use client"

import { useEffect, useRef } from "react"

import type { InterviewCall, Phase } from "@/lib/interview/call"
import { cn } from "@/lib/utils"

const LABEL: Record<Phase, string> = {
  queued: "Waiting for a free interviewer",
  listening: "Listening",
  thinking: "Thinking",
  speaking: "Speaking",
}

/**
 * The interviewer: an abstract shape in the accent colour, not a face. It breathes while it listens, gathers while it thinks, and moves
 * with the real loudness of its voice. The state is always written out as well. Motion follows the actual audio and stops for
 * people who ask for less motion.
 */
export function Presence({ call, phase, size = "lg", className }: { call: InterviewCall | null; phase: Phase | null; size?: "lg" | "sm"; className?: string }) {
  const el = useRef<HTMLDivElement>(null)

  useEffect(() => {
    const node = el.current
    if (!node || !call) return
    if (window.matchMedia("(prefers-reduced-motion: reduce)").matches) return
    let raf = 0
    let smooth = 0
    const tick = () => {
      const target = phase === "speaking" ? call.outputLevel() : phase === "listening" ? call.inputLevel() * 0.35 : 0
      smooth += (target - smooth) * 0.25
      node.style.setProperty("--level", smooth.toFixed(3))
      raf = requestAnimationFrame(tick)
    }
    raf = requestAnimationFrame(tick)
    return () => cancelAnimationFrame(raf)
  }, [call, phase])

  const big = size === "lg"
  return (
    <div className={cn("flex flex-col items-center gap-4", className)}>
      <div
        ref={el}
        data-phase={phase ?? "idle"}
        aria-hidden
        className={cn("presence relative grid place-items-center", big ? "size-52" : "size-20")}
        style={{ "--level": 0 } as React.CSSProperties}
      >
        <span className="presence-halo absolute inset-0 rounded-full border border-primary/25" />
        <span className="presence-halo absolute inset-[12%] rounded-full border border-primary/35 [--delay:1]" />
        <span className="presence-core size-[48%] rounded-full bg-primary shadow-lg shadow-primary/25" />
      </div>
      <p className={cn("font-semibold", big ? "text-sm" : "text-xs")} role="status" aria-live="polite">
        {phase ? LABEL[phase] : "Ready"}
      </p>
    </div>
  )
}
