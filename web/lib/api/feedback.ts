"use client"

import { useMutation } from "@tanstack/react-query"

import { api } from "./client"

export type FeedbackKind = "bug" | "feature" | "feedback"

export type FeedbackInput = {
  kind: FeedbackKind
  title: string
  body: string
  rating?: number
  /** Path of the page the person was on. The API drops any query string. */
  page: string
}

export function useSendFeedback() {
  return useMutation({ mutationFn: (body: FeedbackInput) => api<{ id: string }>("/feedback", "POST", body) })
}
