export type Mic = {
  /** Null when the person answers by typing: the call still needs an audio context to play the interviewer. */
  stream: MediaStream | null
  ctx: AudioContext
  /** Current input loudness, 0 to 1. */
  level: () => number
  stop: () => void
}

/** Opens the microphone with the browser's own echo cancellation, noise suppression and gain control, which keep the interviewer from hearing itself. */
export async function openMic(): Promise<Mic> {
  if (!navigator.mediaDevices?.getUserMedia) throw new Error("unsupported")
  const stream = await navigator.mediaDevices.getUserMedia({
    audio: { echoCancellation: true, noiseSuppression: true, autoGainControl: true, channelCount: 1 },
  })
  const ctx = new AudioContext({ latencyHint: "interactive" })
  const source = ctx.createMediaStreamSource(stream)
  const analyser = ctx.createAnalyser()
  analyser.fftSize = 512
  source.connect(analyser)
  const data = new Uint8Array(analyser.fftSize)
  return {
    stream,
    ctx,
    level: () => {
      analyser.getByteTimeDomainData(data)
      let peak = 0
      for (const v of data) peak = Math.max(peak, Math.abs(v - 128))
      return Math.min(1, peak / 64)
    },
    stop: () => {
      stream.getTracks().forEach((t) => t.stop())
      void ctx.close()
    },
  }
}

/** An audio context with no microphone, for answering by typing. Must be made from a click, so the browser lets it play. */
export function openSilent(): Mic {
  const ctx = new AudioContext({ latencyHint: "interactive" })
  return { stream: null, ctx, level: () => 0, stop: () => void ctx.close() }
}

export function micErrorMessage(err: unknown): string {
  const name = err instanceof DOMException ? err.name : err instanceof Error ? err.message : ""
  if (name === "NotAllowedError" || name === "SecurityError") return "The microphone is blocked. Allow it in your browser's address bar, then try again."
  if (name === "NotFoundError" || name === "OverconstrainedError") return "No microphone found. Plug one in, or answer by typing."
  if (name === "unsupported") return "This browser can't use a microphone here. You can answer by typing."
  return "The microphone didn't start. Try again, or answer by typing."
}
