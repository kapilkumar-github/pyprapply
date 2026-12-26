"use client"

import { useEffect, useRef, useState } from "react"

import { Skeleton } from "@/components/ui/skeleton"
import type { BoardReport, DesignNote, Finding } from "@/lib/api/interviews"
import { cn } from "@/lib/utils"

type Marker = { n: number; x: number; y: number }
type Drawn = { w: number; h: number; markers: Marker[] }

const KIND: Record<string, { label: string; tone: string }> = {
  works: { label: "Works", tone: "bg-success text-white" },
  missing: { label: "Missing", tone: "bg-warning text-white" },
  risky: { label: "Risky", tone: "bg-warning text-white" },
  error: { label: "Mistake", tone: "bg-destructive text-white" },
  ask: { label: "Worth a question", tone: "bg-muted-foreground text-white" },
}

/**
 * The final board, read-only, with a numbered marker on each part a note or a check is about (PRD section 5.6). Markers sit on the picture
 * only in the report, never on the canvas while the person is drawing. Every note names something that is on the board, or says what is missing.
 */
export function BoardReportView({ board }: { board: BoardReport }) {
  const host = useRef<HTMLDivElement>(null)
  const [drawn, setDrawn] = useState<Drawn | null>(null)
  const [failed, setFailed] = useState(false)

  useEffect(() => {
    let live = true
    ;(async () => {
      try {
        window.EXCALIDRAW_ASSET_PATH = "/excalidraw-assets/"
        const x = await import("@excalidraw/excalidraw")
        const els = board.scene.elements as never[]
        const pad = 24
        const svg = await x.exportToSvg({ elements: els, appState: { exportBackground: true, viewBackgroundColor: "#ffffff" }, files: null, exportPadding: pad, skipInliningFonts: true })
        if (!live || !host.current) return
        const [minX, minY] = x.getCommonBounds(els)
        const w = Number(svg.getAttribute("width")) || 1
        const h = Number(svg.getAttribute("height")) || 1
        svg.removeAttribute("width")
        svg.removeAttribute("height")
        svg.setAttribute("preserveAspectRatio", "xMidYMid meet")
        svg.setAttribute("class", "block w-full h-auto")
        svg.setAttribute("role", "img")
        svg.setAttribute("aria-label", "Your final whiteboard. The numbered notes below say what each marker is about.")
        host.current.replaceChildren(svg)
        const byId = new Map((board.scene.elements as { id: string; x: number; y: number; width: number }[]).map((e) => [e.id, e]))
        const markers: Marker[] = []
        const place = (n: number, ids?: string[]) => {
          const e = ids?.map((i) => byId.get(i)).find(Boolean)
          if (e) markers.push({ n, x: (e.x - minX + pad + e.width) / w, y: (e.y - minY + pad) / h })
        }
        board.findings.forEach((f) => place(f.number, f.elementIds))
        board.notes.forEach((nt) => place(nt.number, nt.elementIds))
        setDrawn({ w, h, markers })
      } catch {
        if (live) setFailed(true)
      }
    })()
    return () => {
      live = false
    }
  }, [board])

  const items: { n: number; kind: keyof typeof KIND; component?: string; text: string; prompt?: string }[] = [
    ...board.notes.map((n: DesignNote) => ({ n: n.number, kind: n.kind, component: n.component, text: n.text })),
    ...board.findings.map((f: Finding) => ({ n: f.number, kind: f.kind, component: f.component, text: f.text, prompt: f.prompt })),
  ].sort((a, b) => a.n - b.n)

  return (
    <section className="space-y-3" aria-labelledby="board-h">
      <h2 id="board-h" className="text-sm font-semibold">
        Your final board
      </h2>
      <div className="relative overflow-hidden rounded-xl border bg-white shadow-xs">
        {!drawn && !failed && <Skeleton className="h-64 w-full rounded-none" />}
        {failed && <p className="p-6 text-sm text-muted-foreground">The drawing couldn&apos;t be shown. The notes below still apply.</p>}
        <div ref={host} />
        {drawn?.markers.map((m) => (
          <span
            key={m.n}
            aria-hidden
            className="absolute grid size-5 -translate-x-1/2 -translate-y-1/2 place-items-center rounded-full bg-primary text-[11px] font-bold text-primary-foreground ring-2 ring-white"
            style={{ left: `${m.x * 100}%`, top: `${m.y * 100}%` }}
          >
            {m.n}
          </span>
        ))}
      </div>
      {items.length > 0 && (
        <ol className="divide-y rounded-xl border bg-card shadow-xs">
          {items.map((it) => (
            <li key={`${it.n}-${it.text}`} className="flex gap-3 px-4 py-3">
              <span className="mt-0.5 grid size-5 shrink-0 place-items-center rounded-full bg-primary text-[11px] font-bold text-primary-foreground">{it.n}</span>
              <div className="min-w-0 space-y-0.5">
                <p className="text-sm">
                  <span className={cn("mr-2 rounded px-1.5 py-0.5 text-[11px] font-semibold", KIND[it.kind]?.tone)}>{KIND[it.kind]?.label}</span>
                  {it.component && it.kind !== "missing" && <span className="font-medium">{it.component}. </span>}
                  {it.text}
                </p>
                {it.prompt && it.kind === "ask" && <p className="text-xs text-muted-foreground">The interviewer might have asked: {it.prompt}</p>}
              </div>
            </li>
          ))}
        </ol>
      )}
      <p className="text-xs text-muted-foreground">A design rarely has one right answer. These are prompts to think about, checked against what you drew and what you said, not against one model diagram.</p>
    </section>
  )
}
