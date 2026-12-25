"use client"

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"

import { ApiError, api } from "./client"

export type RoundKey = "hr" | "hiring_manager" | "dsa" | "lld" | "hld" | "ai_engineer" | "machine_coding"
export type Level = "junior" | "mid" | "senior" | "staff"
export type InterviewStatus = "draft" | "ready" | "queued" | "live" | "ended" | "failed"

export type Part = { name: string; minutes: number; goal?: string }

export type RoundInfo = {
  key: RoundKey
  name: string
  interviewer: string
  summary: string
  opens: "conversation" | "code" | "whiteboard"
  lengths: number[]
  recommended: number
  available: boolean
  parts?: Part[]
}

export type InterviewOptions = {
  rounds: RoundInfo[]
  levels: Level[]
  detectedLevel?: Level
  years?: number
  title?: string
}

export type Interview = {
  id: string
  resumeId: string | null
  round: RoundKey
  level: Level
  levelSource: "detected" | "chosen"
  company: string
  jobDescription: string
  status: InterviewStatus
  endReason: string
  minutes: number
  limitSeconds: number
  usedSeconds: number
  startedAt: string | null
  endedAt: string | null
  reportStatus: "none" | "pending" | "running" | "ready" | "failed"
  createdAt: string
  planReady: boolean
}

export type Turn = { seq: number; role: "interviewer" | "candidate"; text: string; startedMs: number; endedMs: number; interrupted: boolean }
export type Artifact = { tool: "notes" | "code" | "board"; version: number; content: unknown; updatedAt: string }
export type Score = { area: string; score: number | null; evidence?: string; note?: string }
export type Point = { text: string; quote: string; atMs: number }
export type Finding = { rule: string; kind: "ask" | "missing" | "risky" | "error"; component?: string; elementIds?: string[]; text: string; prompt: string; number: number }
export type DesignNote = { kind: "works" | "missing" | "risky" | "error"; component?: string; text: string; elementIds?: string[]; number: number }
export type BoardReport = { scene: { elements: unknown[] }; findings: Finding[]; notes: DesignNote[]; text: string }
export type CodeSummary = { runs: number; submits: number; bestPassed: number; total: number; solved: boolean; stages?: number; stagesCleared?: number; hints: number }
export type Report = {
  summary: string
  scores: Score[]
  worked: Point[]
  improve: Point[]
  tighter?: { original: string; better: string }
  practise: string[]
  habits: {
    candidateWords: number
    talkShare: number
    answerCount: number
    longestAnswerWords: number
    longestAnswerSeconds: number
    fillersPer100Words: number
    fillerTop?: string
    answersWithNumbers: number
  }
  coverage: { part: string; minutes: number; reached: boolean }[]
  board?: BoardReport
  code?: CodeSummary
  short: boolean
  assessed: boolean
  notice: string
  made: string
  dropped: number
}
export type Question = { title: string; statement: string }
export type InterviewDetail = { session: Interview; turns: Turn[]; artifacts: Artifact[]; round: RoundInfo; report: Report | null; question: Question | null }

export type StartInput = {
  resumeId: string
  round: RoundKey
  minutes: number
  level?: Level
  jobDescription?: string
  company?: string
}

const keys = {
  all: ["interviews"] as const,
  options: (resumeId: string) => ["interviews", "options", resumeId] as const,
  detail: (id: string) => ["interviews", id] as const,
}

/**
 * Whether interviews are open for this account. The API answers 404 when the feature is off or the account isn't on the list, so the
 * menu can show "Soon" instead of a page that fails.
 */
export function useInterviewsAvailable() {
  const q = useQuery({
    queryKey: keys.options(""),
    queryFn: () => api<InterviewOptions>("/interviews/options"),
    retry: false,
    staleTime: 5 * 60_000,
  })
  return { available: !!q.data && q.data.rounds.some((r) => r.available), loading: q.isPending }
}

export function useInterviewOptions(resumeId: string) {
  return useQuery({
    queryKey: keys.options(resumeId),
    queryFn: () => api<InterviewOptions>(`/interviews/options${resumeId ? `?resumeId=${encodeURIComponent(resumeId)}` : ""}`),
    retry: (count, err) => !(err instanceof ApiError && err.status === 404) && count < 2,
  })
}

export function useInterviews() {
  return useQuery({
    queryKey: keys.all,
    queryFn: () => api<Interview[]>("/interviews"),
    // A new interview is prepared in the background; refresh until its questions are ready.
    refetchInterval: (q) => (q.state.data?.some((i) => i.status === "draft") ? 2000 : false),
  })
}

export function useInterview(id: string) {
  return useQuery({
    queryKey: keys.detail(id),
    queryFn: () => api<InterviewDetail>(`/interviews/${encodeURIComponent(id)}`),
    retry: (count, err) => !(err instanceof ApiError && err.status === 404) && count < 2,
    // Poll while the questions are being prepared, and while the report is being written after the interview.
    refetchInterval: (q) => {
      const s = q.state.data?.session
      if (!s) return false
      if (s.status === "draft") return 1500
      return s.status === "ended" && (s.reportStatus === "pending" || s.reportStatus === "running") ? 2500 : false
    },
  })
}

export function useStartInterview() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (input: StartInput) => api<Interview>("/interviews", "POST", input),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.all }),
  })
}

export function useDeleteInterview() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api<void>(`/interviews/${encodeURIComponent(id)}`, "DELETE"),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.all }),
  })
}

export function useRetryReport(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: () => api<{ reportStatus: string }>(`/interviews/${encodeURIComponent(id)}/report`, "POST"),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.detail(id) }),
  })
}

export type Ticket = { ticket: string; url: string; expiresIn: number; limitSeconds: number }

/** A one-time ticket for the live call. Asking for one is what the Start button does; the clock starts when the voice service accepts it. */
export const mintTicket = (id: string) => api<Ticket>(`/interviews/${encodeURIComponent(id)}/ticket`, "POST")

export const roundLabel = (key: RoundKey) =>
  ({ hr: "HR", hiring_manager: "Hiring manager", dsa: "DSA", lld: "Low-level design", hld: "High-level design", ai_engineer: "AI engineer", machine_coding: "Machine coding" })[key]

export const levelLabel = (l: Level) => ({ junior: "Junior", mid: "Mid-level", senior: "Senior", staff: "Staff and above" })[l]

export type CreditBalance = {
  plan: string
  credits: number
  monthly: number
  renewsOn: string
  dailyLeft: number
  dailyMax: number
  perMinute: number
  /** The longest interview that could start now. */
  minutes: number
  reopens: string
}

/** The monthly credits (1 credit is 1 interview minute) and today's limit. `enabled` is false when credits aren't in use. */
export function useCredits() {
  return useQuery({
    queryKey: ["credits"] as const,
    queryFn: () => api<{ enabled: boolean; balance?: CreditBalance }>("/credits"),
    staleTime: 15_000,
  })
}

export type Features = { legacy: boolean; retiredOn: string; hasLegacyData: boolean }

/** Which parts of the product are open. People with data in the retired parts are told, and can download it. */
export function useFeatures() {
  return useQuery({ queryKey: ["features"] as const, queryFn: () => api<Features>("/features"), staleTime: 5 * 60_000 })
}

/** The timed events of a finished interview, for the engine room replay. */
export function useInterviewEvents(id: string, enabled: boolean) {
  return useQuery({
    queryKey: ["interviews", id, "events"] as const,
    enabled,
    queryFn: async () =>
      (await api<{ seq: number; atMs: number; kind: string; data: Record<string, unknown> | null }[]>(`/interviews/${encodeURIComponent(id)}/events`)).map((e) => ({ at: e.atMs, kind: e.kind, data: e.data })),
  })
}

export type CodeExample = { input: string; expected: string }
export type Stage = { n: number; title: string; requirements: string }
export type CodeRun = { id: number; atMs: number; language: string; stage: number; passed: number; total: number; submitted: boolean; summary: string }
export type CodeInfo = {
  kind: "dsa" | "machine"
  title: string
  statement: string
  difficulty: string
  online: boolean
  languages: string[]
  starters: Record<string, string>
  examples?: CodeExample[]
  hiddenCount?: number
  stages?: Stage[]
  totalStages?: number
  cleared?: number
  files?: Record<string, string>
  runs: CodeRun[]
}
export type TestView = {
  name: string
  hidden: boolean
  verdict: "accepted" | "wrong_answer" | "runtime_error" | "time_limit" | "compile_error" | string
  timeMs: number
  input?: string
  expected?: string
  output?: string
  error?: string
  stage?: number
}
export type RunResult = { tests: TestView[]; passed: number; total: number; fatal?: string; cleared?: boolean; stage?: number; run: CodeRun }

/** The code tool's problem: statement, examples from the visible tests, starter code and past runs. Hidden tests are never in it. */
export function useCodeInfo(id: string, enabled: boolean) {
  return useQuery({
    queryKey: ["interviews", id, "code"] as const,
    enabled,
    queryFn: () => api<CodeInfo>(`/interviews/${encodeURIComponent(id)}/code`),
    retry: (count, err) => !(err instanceof ApiError && err.status === 404) && count < 2,
  })
}

export function useRunCode(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (input: { language?: string; source: string; submit: boolean; stage?: number }) => api<RunResult>(`/interviews/${encodeURIComponent(id)}/runs`, "POST", input),
    // A cleared stage opens the next one.
    onSuccess: () => qc.invalidateQueries({ queryKey: ["interviews", id, "code"] }),
  })
}

export const languageLabel = (l: string) => ({ python: "Python", nodejs: "JavaScript", typescript: "TypeScript", cpp: "C++", go: "Go", java: "Java" })[l] ?? l
