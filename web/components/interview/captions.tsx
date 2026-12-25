"use client"

import { useEffect, useRef } from "react"

import type { Line } from "@/lib/interview/call"
import { cn } from "@/lib/utils"

/** A long live caption shows its end: that is what the person is saying now. */
const tail = (text: string, max = 260) => (text.length > max ? "…" + text.slice(text.length - max).replace(/^\S*\s/, "") : text)

/** Live captions for both sides. Always on, and read out politely to screen readers. */
export function Captions({ lines, className, compact }: { lines: Line[]; className?: string; compact?: boolean }) {
  const end = useRef<HTMLDivElement>(null)
  useEffect(() => {
    end.current?.scrollIntoView({ block: "end", behavior: window.matchMedia("(prefers-reduced-motion: reduce)").matches ? "auto" : "smooth" })
  }, [lines])

  const shown = compact ? lines.slice(-4) : lines.slice(-8)
  if (shown.length === 0) {
    return (
      <p className={cn("text-center text-sm text-muted-foreground", className)} role="status">
        The interviewer will start in a moment.
      </p>
    )
  }
  return (
    <div role="log" aria-label="Conversation captions" aria-live="polite" className={cn("space-y-3 overflow-y-auto", className)}>
      {shown.map((l, i) => {
        const latest = i === shown.length - 1
        return (
          <p key={l.key} className={cn("max-w-prose motion-safe:animate-in motion-safe:duration-(--dur-base) motion-safe:fade-in-0", l.role === "candidate" && "ml-auto text-right")}>
            <span className="block text-[11px] font-bold tracking-wider text-muted-foreground uppercase">{l.role === "interviewer" ? "Interviewer" : "You"}</span>
            <span className={cn("transition-colors duration-(--dur-base)", compact ? "text-sm" : latest ? "text-lg" : "text-base", !l.final && "text-muted-foreground", !latest && l.final && "line-clamp-3 text-foreground/80")}>
              {l.role === "candidate" && !l.final ? tail(l.text) : l.text}
            </span>
          </p>
        )
      })}
      <div ref={end} />
    </div>
  )
}
