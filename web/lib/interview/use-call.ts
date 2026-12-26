"use client"

import { useSyncExternalStore } from "react"

import type { InterviewCall } from "./call"
import type { CallState } from "./call"

const idle: CallState = {
  status: "idle",
  phase: null,
  queuePosition: 0,
  lines: [],
  remainingMs: null,
  limitMs: 0,
  error: null,
  muted: false,
  notice: null,
  endReason: null,
  saved: {},
  suggested: null,
  events: [],
}
const noop = () => () => {}

/** The call's state, as React state. A null call is the idle state. */
export function useCall(call: InterviewCall | null): CallState {
  return useSyncExternalStore(call ? call.subscribe : noop, call ? call.getState : () => idle, () => idle)
}

export const formatClock = (ms: number | null) => {
  if (ms === null) return "--:--"
  const s = Math.max(0, Math.ceil(ms / 1000))
  return `${Math.floor(s / 60)
    .toString()
    .padStart(2, "0")}:${(s % 60).toString().padStart(2, "0")}`
}
