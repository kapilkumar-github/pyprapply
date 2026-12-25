"use client"

import { useCallback, useEffect, useRef, useState } from "react"

/**
 * The optional camera (PRD section 3.3). It only shows the person to themselves, to make the interview feel real. The video is shown in a
 * <video> element and nowhere else: it is never attached to a socket, a recorder, a canvas or a model. (An ESLint rule keeps the browser APIs
 * that could do that out of the interview code.) The camera is asked for only when the person switches it on, separately from the
 * microphone, and the track is stopped when they switch it off, leave the page or end the call, so the camera light goes out.
 */
export type Camera = {
  on: boolean
  stream: MediaStream | null
  error: string | null
  busy: boolean
  toggle: () => void
}

export function cameraErrorMessage(err: unknown): string {
  const name = err instanceof DOMException ? err.name : ""
  if (name === "NotAllowedError" || name === "SecurityError") return "The camera is blocked. You can carry on without it."
  if (name === "NotFoundError" || name === "OverconstrainedError") return "No camera found. You can carry on without it."
  return "The camera didn't start. You can carry on without it."
}

export function useCamera(): Camera {
  const [stream, setStream] = useState<MediaStream | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const current = useRef<MediaStream | null>(null)

  const stop = useCallback(() => {
    current.current?.getTracks().forEach((t) => t.stop())
    current.current = null
    setStream(null)
  }, [])

  const toggle = useCallback(async () => {
    if (current.current) return stop()
    setBusy(true)
    setError(null)
    try {
      const s = await navigator.mediaDevices.getUserMedia({ video: { facingMode: "user", width: { ideal: 640 }, height: { ideal: 480 } }, audio: false })
      current.current = s
      setStream(s)
    } catch (err) {
      setError(cameraErrorMessage(err)) // refusing changes nothing else, and isn't asked about again unless they switch it on again
    } finally {
      setBusy(false)
    }
  }, [stop])

  useEffect(() => stop, [stop]) // leaving the page turns the camera off

  return { on: !!stream, stream, error, busy, toggle }
}

/** Whether a camera could be asked for at all, for hiding the switch. */
export const cameraSupported = () => typeof navigator !== "undefined" && !!navigator.mediaDevices?.getUserMedia
