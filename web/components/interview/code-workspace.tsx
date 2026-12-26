"use client"

import { useCallback, useEffect, useRef, useState } from "react"
import { Check, CircleAlert, CircleCheck, CircleX, Clock, LoaderCircle, Play, SendHorizontal, WifiOff } from "lucide-react"

import { CodeEditor } from "@/components/code/editor"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Skeleton } from "@/components/ui/skeleton"
import { ApiError, errorMessage } from "@/lib/api/client"
import { languageLabel, useCodeInfo, useRunCode, type CodeInfo, type RunResult, type TestView } from "@/lib/api/interviews"
import type { InterviewCall } from "@/lib/interview/call"
import { cn } from "@/lib/utils"

const FILE: Record<string, string> = { python: "main.py", nodejs: "main.js", typescript: "main.ts", cpp: "main.cpp", go: "main.go", java: "Main.java" }

const VERDICT: Record<string, string> = {
  accepted: "Passed",
  wrong_answer: "Wrong answer",
  runtime_error: "Crashed",
  time_limit: "Too slow",
  compile_error: "Didn't compile",
}

/**
 * The code tool of DSA and machine coding rounds: the problem beside an editor, Run (the visible tests), Submit (every test; hidden ones show only
 * pass or fail), and the results. The code is also sent to the interviewer as it is typed. What the interviewer hears about the results comes from the
 * server's own judge, not from this page.
 */
export function CodeWorkspace({ id, call, initial, startVersion, live }: { id: string; call: InterviewCall; initial: { language?: string; source?: string } | null; startVersion: number; live: boolean }) {
  const info = useCodeInfo(id, true)
  if (info.isPending) {
    return (
      <div className="grid h-full min-h-[28rem] gap-3 lg:grid-cols-[minmax(16rem,22rem)_1fr]" aria-busy="true">
        <Skeleton className="h-full min-h-48 rounded-xl" />
        <Skeleton className="h-full min-h-72 rounded-xl" />
      </div>
    )
  }
  if (info.isError) {
    const gone = info.error instanceof ApiError && info.error.status === 404
    return (
      <Alert variant="destructive">
        <CircleAlert />
        <AlertTitle>{gone ? "No problem for this interview" : "Couldn't load the problem"}</AlertTitle>
        <AlertDescription className="flex flex-wrap items-center gap-3">
          {gone ? "This round has nothing to run." : "Check your connection."}
          {!gone && (
            <Button type="button" size="sm" variant="outline" onClick={() => info.refetch()}>
              Try again
            </Button>
          )}
        </AlertDescription>
      </Alert>
    )
  }
  return <Workspace id={id} call={call} info={info.data} initial={initial} startVersion={startVersion} live={live} />
}

function Workspace({ id, call, info, initial, startVersion, live }: { id: string; call: InterviewCall; info: CodeInfo; initial: { language?: string; source?: string } | null; startVersion: number; live: boolean }) {
  const machine = info.kind === "machine"
  const langs = info.languages
  // The language last used in this interview, else the one chosen last time, else the first the runner offers.
  const [lang, setLang] = useState(() => {
    const remembered = typeof window === "undefined" ? null : window.localStorage.getItem("pypr.interview.lang")
    if (initial?.language && langs.includes(initial.language)) return initial.language
    if (remembered && langs.includes(remembered)) return remembered
    return langs[0] ?? "nodejs"
  })
  // One draft for each language, so switching never loses work.
  const [first] = useState(() => initial?.source ?? (machine ? (Object.values(info.files ?? {})[0] ?? "") : (info.starters[lang] ?? "")))
  const drafts = useRef<Record<string, string>>({ [lang]: first })
  const [source, setSource] = useState(first)
  const version = useRef(startVersion)
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null)
  const dirty = useRef(false)
  const run = useRunCode(id)
  const [result, setResult] = useState<(RunResult & { submitted: boolean; seq: number }) | null>(null)
  const seq = useRef(0)
  const [stage, setStage] = useState<number | null>(null)

  const flush = useCallback(() => {
    if (timer.current) clearTimeout(timer.current)
    timer.current = null
    if (!dirty.current) return
    dirty.current = false
    version.current += 1
    call.saveArtifact("code", version.current, { language: lang, source: drafts.current[lang] ?? "" })
  }, [call, lang])
  useEffect(() => flush, [flush])

  const edit = (v: string) => {
    drafts.current[lang] = v
    setSource(v)
    dirty.current = true
    if (timer.current) clearTimeout(timer.current)
    timer.current = setTimeout(flush, 1500)
  }
  const pick = (l: string) => {
    flush()
    drafts.current[l] ??= info.starters[l] ?? ""
    window.localStorage.setItem("pypr.interview.lang", l)
    setLang(l)
    setSource(drafts.current[l])
    dirty.current = true
    timer.current = setTimeout(flush, 300)
  }

  const openStage = info.stages?.[info.stages.length - 1]?.n ?? 1
  const current = stage ?? openStage
  const submit = (submitted: boolean) => {
    flush() // the interviewer should see the code that is being judged
    setResult(null)
    run.mutate(
      { language: machine ? undefined : lang, source: drafts.current[lang] ?? "", submit: submitted, stage: machine ? current : undefined },
      { onSuccess: (r) => setResult({ ...r, submitted, seq: ++seq.current }) },
    )
  }
  const err = run.error
  const offline = !info.online || (err instanceof ApiError && err.code === "code_runs_offline")
  const busy = run.isPending
  const canRun = live && !offline && !busy && source.trim() !== ""

  return (
    <div className="grid h-full min-h-[30rem] gap-3 lg:grid-cols-[minmax(16rem,24rem)_1fr]">
      <section className="min-h-0 space-y-4 overflow-y-auto rounded-xl border bg-card p-4 shadow-xs" aria-label="The problem">
        <div className="space-y-1">
          <div className="flex flex-wrap items-center gap-2">
            <h2 className="text-sm font-semibold">{info.title}</h2>
            <Badge variant="secondary" className="text-[10px] capitalize">
              {info.difficulty}
            </Badge>
          </div>
          <p className="max-w-prose text-sm whitespace-pre-wrap text-muted-foreground">{info.statement}</p>
        </div>
        {info.examples && info.examples.length > 0 && (
          <div className="space-y-2">
            <h3 className="text-xs font-semibold">Examples</h3>
            {info.examples.map((e, i) => (
              <div key={i} className="space-y-1 rounded-lg bg-muted p-2.5 font-mono text-xs">
                <p>
                  <span className="text-muted-foreground">Input </span>
                  <span className="whitespace-pre-wrap">{e.input.trim()}</span>
                </p>
                <p>
                  <span className="text-muted-foreground">Output </span>
                  <span className="whitespace-pre-wrap">{e.expected.trim()}</span>
                </p>
              </div>
            ))}
            <p className="text-xs text-muted-foreground">
              Read from standard input, print to standard output.
              {info.hiddenCount ? ` ${info.hiddenCount} more tests are hidden. Submit checks them all.` : ""}
            </p>
          </div>
        )}
        {machine && info.stages && (
          <div className="space-y-2">
            <h3 className="text-xs font-semibold">
              Stages ({info.cleared ?? 0} of {info.totalStages} cleared)
            </h3>
            <ol className="space-y-2">
              {info.stages.map((s) => (
                <li key={s.n}>
                  <button
                    type="button"
                    onClick={() => setStage(s.n)}
                    aria-current={s.n === current}
                    className={cn("w-full rounded-lg border p-2.5 text-left text-sm outline-none transition-colors hover:bg-muted focus-visible:ring-3 focus-visible:ring-ring/50", s.n === current && "border-primary bg-accent hover:bg-accent")}
                  >
                    <span className="flex items-center gap-2 font-medium">
                      {s.n <= (info.cleared ?? 0) ? <CircleCheck className="size-4 text-success" aria-label="Cleared" /> : <Clock className="size-4 text-muted-foreground" aria-hidden />}
                      Stage {s.n}: {s.title}
                    </span>
                    <span className="mt-1 block text-xs whitespace-pre-wrap text-muted-foreground">{s.requirements}</span>
                  </button>
                </li>
              ))}
            </ol>
            {(info.totalStages ?? 0) > info.stages.length && <p className="text-xs text-muted-foreground">The next stage opens when you clear this one.</p>}
          </div>
        )}
      </section>

      <div className="flex min-h-0 flex-col gap-2">
        <div className="flex flex-wrap items-center justify-between gap-2">
          {machine ? (
            <span className="text-sm font-semibold">index.js</span>
          ) : (
            <Select value={lang} onValueChange={pick} disabled={langs.length === 0}>
              <SelectTrigger aria-label="Language" className="w-44" size="sm">
                <SelectValue placeholder="Language" />
              </SelectTrigger>
              <SelectContent>
                {langs.map((l) => (
                  <SelectItem key={l} value={l}>
                    {languageLabel(l)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          )}
          <div className="flex items-center gap-2">
            <Button type="button" size="sm" variant="outline" disabled={!canRun} onClick={() => submit(false)}>
              {busy ? <LoaderCircle className="animate-spin" data-icon="inline-start" /> : <Play data-icon="inline-start" />}
              Run
            </Button>
            <Button type="button" size="sm" disabled={!canRun} onClick={() => submit(true)}>
              <SendHorizontal data-icon="inline-start" />
              Submit
            </Button>
          </div>
        </div>

        {offline && (
          <Alert>
            <WifiOff />
            <AlertTitle>Running code is offline</AlertTitle>
            <AlertDescription>You can keep writing and talk it through. The interviewer sees your code.</AlertDescription>
          </Alert>
        )}

        <div className="min-h-64 flex-1 overflow-hidden rounded-xl border">
          <CodeEditor key={`${lang}-${machine ? "js" : "x"}`} file={machine ? "index.js" : (FILE[lang] ?? "main.txt")} value={source} onChange={edit} onRun={() => canRun && submit(false)} />
        </div>

        <Results result={result} error={err && !offline ? (errorMessage(err) ?? "Couldn't run that. Try again.") : null} busy={busy} />
      </div>
    </div>
  )
}

function Results({ result, error, busy }: { result: (RunResult & { submitted: boolean; seq: number }) | null; error: string | null; busy: boolean }) {
  if (busy) {
    return (
      <p className="flex items-center gap-2 rounded-xl border bg-card px-4 py-3 text-sm text-muted-foreground" role="status">
        <LoaderCircle className="size-4 animate-spin" aria-hidden /> Running your code…
      </p>
    )
  }
  if (error) {
    return (
      <p role="alert" className="rounded-xl border border-destructive/30 bg-destructive/10 px-4 py-3 text-sm">
        {error}
      </p>
    )
  }
  if (!result) {
    return <p className="rounded-xl border border-dashed bg-card px-4 py-3 text-sm text-muted-foreground">Run checks the visible tests. Submit checks all of them.</p>
  }
  const all = result.total > 0 && result.passed === result.total
  return (
    <section className="max-h-64 space-y-2 overflow-y-auto rounded-xl border bg-card p-3 shadow-xs" aria-label="Test results" aria-live="polite">
      <p className={cn("flex items-center gap-2 text-sm font-semibold", all && result.submitted ? "text-success" : "")}>
        {/* Passing every test of a submit gets one small ring, once. Nothing else celebrates. */}
        <span key={result.seq} className={cn("relative grid place-items-center", all && result.submitted && "celebrate")}>
          {all ? <CircleCheck className="size-4" aria-hidden /> : <CircleX className="size-4 text-destructive" aria-hidden />}
        </span>
        {result.passed} of {result.total} passed{result.submitted ? " (every test)" : " (visible tests)"}
        {result.cleared && <span className="ml-1 rounded bg-success px-1.5 py-0.5 text-[11px] font-semibold text-white">Stage {result.stage} cleared</span>}
      </p>
      {result.fatal && <pre className="rounded-lg bg-muted p-2 font-mono text-xs whitespace-pre-wrap">{result.fatal}</pre>}
      <ul className="space-y-1.5">
        {result.tests.map((t, i) => (
          <TestRow key={`${result.seq}-${i}`} t={t} index={i} />
        ))}
      </ul>
    </section>
  )
}

/** Results arrive in order: each row settles in a beat after the one before. */
function TestRow({ t, index }: { t: TestView; index: number }) {
  const ok = t.verdict === "accepted"
  return (
    <li
      className="rounded-lg border px-3 py-2 text-sm motion-safe:animate-in motion-safe:duration-(--dur-base) motion-safe:fade-in-0 motion-safe:slide-in-from-bottom-1 motion-safe:fill-mode-backwards"
      style={{ animationDelay: `${Math.min(index, 8) * 50}ms` }}
    >
      <p className="flex items-center gap-2">
        {ok ? <Check className="size-4 text-success" aria-hidden /> : <CircleX className="size-4 text-destructive" aria-hidden />}
        <span className="font-medium">{t.hidden ? "Hidden test" : t.name}</span>
        <span className="text-xs text-muted-foreground">{VERDICT[t.verdict] ?? t.verdict}</span>
        <span className="ml-auto text-xs text-muted-foreground tabular-nums">{t.timeMs} ms</span>
      </p>
      {!t.hidden && !ok && (
        <div className="mt-1.5 space-y-1 font-mono text-xs">
          {t.input !== undefined && t.input !== "" && <p className="whitespace-pre-wrap"><span className="text-muted-foreground">Input </span>{t.input.trim()}</p>}
          {t.expected !== undefined && t.expected !== "" && <p className="whitespace-pre-wrap"><span className="text-muted-foreground">Expected </span>{t.expected.trim()}</p>}
          {t.output !== undefined && <p className="whitespace-pre-wrap"><span className="text-muted-foreground">Got </span>{t.output.trim() || "(nothing)"}</p>}
          {t.error && <p className="whitespace-pre-wrap text-destructive">{t.error}</p>}
        </div>
      )}
    </li>
  )
}
