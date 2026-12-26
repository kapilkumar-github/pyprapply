"use client"

import { useCallback, useEffect, useRef } from "react"
import { useTheme } from "next-themes"
import { Excalidraw } from "@excalidraw/excalidraw"
import "@excalidraw/excalidraw/index.css"

import type { InterviewCall } from "@/lib/interview/call"

declare global {
  interface Window {
    EXCALIDRAW_ASSET_PATH?: string
  }
}

// Fonts come from this site, not a CDN. Set when this module loads, which is before Excalidraw first renders.
if (typeof window !== "undefined") window.EXCALIDRAW_ASSET_PATH = "/excalidraw-assets/"

type Elements = readonly { id: string; version: number; isDeleted?: boolean }[]

/** A drawing's identity: each element and its version. Excalidraw calls onChange for a mouse move too, so only a real change is sent. */
const signature = (els: Elements) => els.map((e) => `${e.id}:${e.version}`).join("|")

/**
 * The standard Excalidraw, unchanged (PRD section 5.1): its own toolbar, menus and shortcuts, so nothing is new to learn. Only two things are
 * switched off: inserting images (a picture can't be checked) and its text-to-diagram AI (it would draw the answer). The drawing is sent to the
 * interviewer, as the scene, a moment after the last change.
 */
export default function WhiteboardInner({ call, initial, startVersion }: { call: InterviewCall; initial: unknown; startVersion: number }) {
  const { resolvedTheme } = useTheme()
  const version = useRef(startVersion)
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null)
  const pending = useRef<Elements | null>(null)
  const sent = useRef(signature(((initial as { elements?: Elements } | null)?.elements ?? []) as Elements))

  const flush = useCallback(() => {
    if (timer.current) clearTimeout(timer.current)
    timer.current = null
    if (!pending.current) return
    version.current += 1
    sent.current = signature(pending.current)
    const elements = pending.current.filter((e) => !e.isDeleted)
    pending.current = null
    call.saveArtifact("board", version.current, { type: "excalidraw", elements })
  }, [call])
  useEffect(() => flush, [flush])

  const seed = initial as { elements?: never[] } | null
  return (
    <div className="h-full min-h-[24rem] w-full" aria-label="Whiteboard">
      <Excalidraw
        theme={resolvedTheme === "dark" ? "dark" : "light"}
        initialData={seed?.elements ? { elements: seed.elements, scrollToContent: true } : undefined}
        UIOptions={{ tools: { image: false } }}
        aiEnabled={false}
        onChange={(elements) => {
          const els = elements as Elements
          if (signature(els) === sent.current) {
            pending.current = null // back to what was last sent
            return
          }
          pending.current = els
          if (!timer.current) timer.current = setTimeout(flush, 1500) // at most one save every second and a half, however long they keep drawing
        }}
      />
    </div>
  )
}
