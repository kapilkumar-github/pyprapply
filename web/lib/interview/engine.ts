/** The engine room's numbers, worked out from the timed events the voice service records (PRD section 11). Nothing here is made up: a value the
 * events don't contain is null, and the screen says "not reported". */

export type EngineEvent = {
  at: number
  kind: string
  data: Record<string, unknown> | null
  /** When this browser received it (performance.now), so "working right now" doesn't depend on the server's clock. */
  seen?: number
}

export type ReplyTiming = {
  n: number
  /** When the answer was taken as finished, in ms from the start of the call. */
  at: number
  /** Last speech-to-text work for the answer, ms. */
  stt: number | null
  /** From the end of the speech to taking the answer as finished: the end-of-answer wait, ms. */
  wait: number | null
  /** From asking the model to its first word, ms. */
  firstToken: number | null
  /** From asking the model to the first sound of the voice, ms. */
  firstAudio: number | null
  interrupted: boolean
}

const num = (d: Record<string, unknown> | null, k: string) => (d && typeof d[k] === "number" ? (d[k] as number) : null)

export function replyTimings(events: EngineEvent[]): ReplyTiming[] {
  const out: ReplyTiming[] = []
  let lastSpeechEnd: number | null = null
  let lastStt: { at: number; ms: number } | null = null
  let cur: ReplyTiming | null = null
  for (const e of events) {
    switch (e.kind) {
      case "speech_end":
        lastSpeechEnd = e.at
        break
      case "stt_done":
        lastStt = { at: e.at, ms: num(e.data, "ms") ?? 0 }
        break
      case "turn_end":
        cur = { n: out.length + 1, at: e.at, stt: lastStt?.ms ?? null, wait: lastStt ? Math.max(0, e.at - lastStt.at) : lastSpeechEnd !== null ? e.at - lastSpeechEnd : null, firstToken: null, firstAudio: null, interrupted: false }
        out.push(cur)
        lastStt = null // the next answer starts fresh: a typed answer has no speech to text, and says so
        lastSpeechEnd = null
        break
      case "llm_first_token":
        if (cur && cur.firstToken === null) cur.firstToken = num(e.data, "ms")
        break
      case "tts_first_audio":
        if (cur && cur.firstAudio === null) cur.firstAudio = num(e.data, "sinceReplyMs")
        break
      case "interrupted":
        if (cur) cur.interrupted = true
        break
    }
  }
  return out
}

export type EngineTotals = { replies: number; interruptions: number; errors: number; model: string | null; promptTokens: number; completionTokens: number; cost: number }

export function engineTotals(events: EngineEvent[]): EngineTotals {
  const t: EngineTotals = { replies: 0, interruptions: 0, errors: 0, model: null, promptTokens: 0, completionTokens: 0, cost: 0 }
  for (const e of events) {
    if (e.kind === "llm_done") {
      t.replies++
      t.promptTokens += num(e.data, "promptTokens") ?? 0
      t.completionTokens += num(e.data, "completionTokens") ?? 0
      t.cost += num(e.data, "cost") ?? 0
      const m = e.data && typeof e.data.model === "string" ? (e.data.model as string) : ""
      if (m) t.model = m
    } else if (e.kind === "interrupted") t.interruptions++
    else if (e.kind === "error") t.errors++
  }
  return t
}

/** Which stage of the pipeline is working right now, from the newest event. */
export function activeStage(events: EngineEvent[], now: number): "listen" | "transcribe" | "think" | "speak" | null {
  const last = events[events.length - 1]
  if (!last || last.seen === undefined || now - last.seen > 1500) return null
  switch (last.kind) {
    case "speech_start":
    case "speech_end":
      return "listen"
    case "stt_start":
      return "transcribe"
    case "turn_end":
    case "llm_start":
    case "llm_first_token":
      return "think"
    case "tts_start":
    case "tts_first_audio":
      return "speak"
    default:
      return null
  }
}

export const median = (xs: number[]) => {
  if (!xs.length) return null
  const s = [...xs].sort((a, b) => a - b)
  return s[Math.floor(s.length / 2)]
}
