"use client"

import { useCallback, useEffect, useRef, useState } from "react"

import { CodeEditor } from "@/components/code/editor"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import type { InterviewCall } from "@/lib/interview/call"

const LANGS = [
  { id: "javascript", name: "JavaScript", file: "scratch.js" },
  { id: "typescript", name: "TypeScript", file: "scratch.ts" },
  { id: "other", name: "Other (no colours)", file: "scratch.txt" },
] as const

/** A scratchpad for code. Nothing runs here: the interviewer reads it, with line numbers, and talks about it. */
export function ScratchCode({ call, initial, startVersion }: { call: InterviewCall; initial: { language?: string; source?: string } | null; startVersion: number }) {
  const [lang, setLang] = useState<(typeof LANGS)[number]["id"]>((LANGS.find((l) => l.id === initial?.language)?.id ?? "javascript"))
  const [text, setText] = useState(initial?.source ?? "")
  const source = useRef(text)
  const version = useRef(startVersion)
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null)
  const dirty = useRef(false)

  const flush = useCallback(() => {
    if (timer.current) clearTimeout(timer.current)
    timer.current = null
    if (!dirty.current) return
    dirty.current = false
    version.current += 1
    call.saveArtifact("code", version.current, { language: lang, source: source.current })
  }, [call, lang])
  useEffect(() => flush, [flush])

  const file = LANGS.find((l) => l.id === lang)!.file
  return (
    <div className="flex h-full min-h-[24rem] flex-col gap-2">
      <div className="flex items-center justify-between gap-3">
        <h2 className="text-sm font-semibold">Code</h2>
        <Select
          value={lang}
          onValueChange={(v) => {
            setLang(v as typeof lang)
            dirty.current = true
            if (timer.current) clearTimeout(timer.current)
            timer.current = setTimeout(flush, 300)
          }}
        >
          <SelectTrigger aria-label="Language" className="w-44" size="sm">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {LANGS.map((l) => (
              <SelectItem key={l.id} value={l.id}>
                {l.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      <div className="min-h-0 flex-1 overflow-hidden rounded-xl border">
        <CodeEditor
          key={file}
          file={file}
          value={text}
          onRun={() => {}}
          onChange={(v) => {
            source.current = v
            setText(v)
            dirty.current = true
            if (timer.current) clearTimeout(timer.current)
            timer.current = setTimeout(flush, 1500)
          }}
        />
      </div>
      <p className="text-xs text-muted-foreground">The interviewer sees what you write here, but nothing is run.</p>
    </div>
  )
}
