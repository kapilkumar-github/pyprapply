"use client"

import { createContext, useContext } from "react"

import type { InterviewDetail } from "@/lib/api/interviews"

export type Tool = "conversation" | "notes" | "code" | "board" | "engine"

/**
 * What differs between a signed-in interview and the public demo, so the preparation screen, the call and the rest are the same components
 * for both. A component outside any provider gets the signed-in values.
 */
export type InterviewMode = {
  /** The API path of this kind of interview, under /api. */
  base: string
  demo: boolean
  /** The tools on the rail. */
  tools: readonly Tool[]
  /** Where "back" goes. Without it: the Mock interview page. */
  exit?: { label: string; go: () => void }
  /** Shown at the top of the preparation screen and the end screen: the demo page's bar. */
  header?: React.ReactNode
  /** A short notice repeated on the preparation screen. */
  notice?: string
  /** What happens to the person's data, on the preparation screen. */
  privacy: string
  /** What a finished interview shows. Without it, the report page. */
  end?: (detail: InterviewDetail) => React.ReactNode
}

export const ALL_TOOLS: readonly Tool[] = ["conversation", "notes", "code", "board", "engine"]

export const signedInMode: InterviewMode = {
  base: "/interviews",
  demo: false,
  tools: ALL_TOOLS,
  privacy:
    "Your voice is processed on our server and isn't stored. The text of your answers, your notes, and parts of your resume and the job description go to an AI provider through OpenRouter. The transcript and your notes are saved to your account until you delete them.",
}

const Context = createContext<InterviewMode>(signedInMode)

export const InterviewModeProvider = Context.Provider
export const useInterviewMode = () => useContext(Context)
