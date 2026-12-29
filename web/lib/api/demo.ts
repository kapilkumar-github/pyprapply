"use client"

import { useMutation, useQuery } from "@tanstack/react-query"

import { ApiError, api } from "./client"
import type { Interview } from "./interviews"
import { uploadBody } from "./resumes"

/** The public demo interview (no account). Everything here goes to /api/demo, with the visitor's own cookie. */

export type DemoOptions = {
  online: boolean
  /** Why it is offline: disabled, interviews, voice. */
  offline?: string
  minutes: number
  /** The sample resume. Only the name shown for it is ever sent. */
  owner?: { name: string }
  /** Demos this visitor can still start today. Absent when there is no limit. */
  triesLeft?: number
}

export const demoOptionsKey = ["demo", "options"] as const

export function useDemoOptions() {
  return useQuery({
    queryKey: demoOptionsKey,
    queryFn: () => api<DemoOptions>("/demo/options"),
    retry: 1,
  })
}

export type DemoResume = "owner" | "upload"

export function useCreateDemo() {
  return useMutation({
    mutationFn: (input: { resume: DemoResume; importId?: string }) => api<Interview>("/demo/interviews", "POST", input),
  })
}

const POLL_MS = 1500
const POLL_LIMIT_MS = 120_000

/**
 * Reads an uploaded resume on the server and gives back the id of what it read, and the name shown for it. The file is not saved and what it
 * said is not sent back: the id only lets the next request make the interview from it.
 */
export async function readDemoResume(file: File): Promise<{ id: string; name: string }> {
  const { id } = await api<{ id: string }>("/demo/resume-imports", "POST", await uploadBody(file))
  const deadline = Date.now() + POLL_LIMIT_MS
  while (Date.now() < deadline) {
    await new Promise((resolve) => setTimeout(resolve, POLL_MS))
    const job = await api<{ status: "pending" } | { status: "done"; resume: { name: string } }>(`/demo/resume-imports/${encodeURIComponent(id)}`)
    if (job.status === "done") return { id, name: job.resume.name }
  }
  throw new ApiError(504, "timeout", "This is taking too long. Try again in a minute.")
}
