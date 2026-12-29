import { useQuery } from "@tanstack/react-query"

import { api } from "./client"

export type AdminStats = {
  totals: {
    users: number
    verifiedUsers: number
    resumes: number
    publicResumes: number
    downloads: number
    publicViews: number
  }
  daily: { date: string; signups: number; resumes: number; downloads: number }[]
  recentSignups: { name: string; email: string; verified: boolean; createdAt: string }[]
  updatedAt: string
}

/** The backend is the only thing that checks the code: a wrong one comes back as a 401. */
export function useAdminStats(code: string) {
  return useQuery({
    queryKey: ["admin-stats", code],
    queryFn: () => api<AdminStats>("/admin/stats", "GET", undefined, { "X-Admin-Code": code }),
    retry: false,
    refetchInterval: 60_000,
  })
}

export type WatchTarget = {
  key: "normal_end" | "fault" | "reply_p50" | "reply_p95" | "repeat" | "cost"
  label: string
  unit: "pct" | "ms" | "usd"
  value: number | null
  previous: number | null
  target: number
  goal: "atLeast" | "atMost"
  /** `early` means there are too few interviews to judge the figure yet. */
  status: "met" | "miss" | "early" | "nodata"
  sample: number
  note: string
}

export type WatchDay = {
  date: string
  started: number
  completed: number
  faulted: number
  other: number
  replyP50: number | null
  replyP95: number | null
  spendUsd: number
}

export type AdminWatch = {
  days: number
  from: string
  to: string
  live: { live: number; queued: number }
  targets: WatchTarget[]
  funnel: { label: string; count: number }[]
  daily: WatchDay[]
  stages: { key: string; label: string; p50: number; p95: number; samples: number }[]
  rounds: { round: string; started: number; finished: number; completed: number; avgMinutes: number; costPerStart: number | null; completedRate: number | null }[]
  spend: {
    totalUsd: number
    todayUsd: number
    perStartUsd: number | null
    byPurpose: { name: string; usd: number; calls: number }[]
    byModel: { name: string; usd: number; calls: number }[]
    modelCalls: number
    avgCallMs: number | null
  }
  ends: { name: string; count: number }[]
  errors: { name: string; count: number }[]
  reports: { name: string; count: number }[]
  /** The public demo page, as its own total. It is left out of every other number. */
  demo: { starts: number; completed: number; uploads: number; minutes: number; costUsd: number }
  updatedAt: string
}

export type WatchRange = 7 | 30 | 90

/** Interview health for the admin: totals and percentiles over many interviews, never one person's session. */
export function useAdminWatch(code: string, days: WatchRange, enabled = true) {
  return useQuery({
    queryKey: ["admin-watch", code, days],
    queryFn: () => api<AdminWatch>(`/admin/watch?days=${days}`, "GET", undefined, { "X-Admin-Code": code }),
    enabled,
    retry: false,
    refetchInterval: 30_000,
    placeholderData: (prev) => prev, // keep the last range on screen while the next one loads
  })
}
