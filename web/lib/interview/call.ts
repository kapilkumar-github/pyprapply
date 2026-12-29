import type { EngineEvent } from "./engine"
import type { Mic } from "./mic"

/** The live call with the voice service (docs/ai-interviewer-prd.md section 6.4). */

export type Phase = "queued" | "listening" | "thinking" | "speaking"
export type CallStatus = "idle" | "connecting" | "live" | "ended" | "dropped" | "failed"

export type Line = { key: string; role: "interviewer" | "candidate"; text: string; final: boolean }

export type CallState = {
  status: CallStatus
  phase: Phase | null
  queuePosition: number
  lines: Line[]
  remainingMs: number | null
  limitMs: number
  error: string | null
  muted: boolean
  notice: "five_minutes" | "one_minute" | null
  endReason: string | null
  /** Highest saved version of each tool, as the server confirmed. */
  saved: Record<string, number>
  /** A tool the interviewer thinks would help. The screen highlights it; the person decides. */
  suggested: string | null
  /** The voice service's timed events for the engine room, newest last. */
  events: EngineEvent[]
}

type Frame = {
  type: string
  [k: string]: unknown
}

const initial: CallState = {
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

export class InterviewCall {
  private ws: WebSocket | null = null
  private state: CallState = initial
  private listeners = new Set<() => void>()
  private playCtx: AudioContext
  private out: GainNode
  private analyser: AnalyserNode
  private outBuf = new Uint8Array(256)
  private sources = new Set<AudioBufferSourceNode>()
  private nextTime = 0
  private replyRate = 24000
  private ignoreUpTo = 0
  private worklet: AudioWorkletNode | null = null
  private detached = false
  /** The server said the interview is over. Its closing words are still playing, and closing the socket afterwards is not a dropped call. */
  private over = false

  constructor(
    private url: string,
    private ticket: string,
    private mic: Mic,
  ) {
    this.playCtx = mic.ctx
    this.out = this.playCtx.createGain()
    this.analyser = this.playCtx.createAnalyser()
    this.analyser.fftSize = 512
    this.out.connect(this.analyser)
    this.analyser.connect(this.playCtx.destination)
  }

  // --- state, for useSyncExternalStore ---
  subscribe = (fn: () => void) => {
    this.listeners.add(fn)
    return () => this.listeners.delete(fn)
  }
  getState = () => this.state
  private set(patch: Partial<CallState>) {
    this.state = { ...this.state, ...patch }
    this.listeners.forEach((l) => l())
  }

  /** How loud the interviewer is right now, 0 to 1. Read every frame by the animation, never stored in React state. */
  outputLevel(): number {
    this.analyser.getByteTimeDomainData(this.outBuf)
    let peak = 0
    for (const v of this.outBuf) peak = Math.max(peak, Math.abs(v - 128))
    return Math.min(1, peak / 80)
  }
  inputLevel = () => this.mic.level()
  /** The microphone, so a reconnect can reuse it without asking the person again. */
  micHandle = () => this.mic

  async connect() {
    this.set({ status: "connecting", error: null })
    if (this.playCtx.state === "suspended") await this.playCtx.resume()
    await this.playCtx.audioWorklet.addModule("/interview-worklet.js")
    const ws = new WebSocket(this.url)
    ws.binaryType = "arraybuffer"
    this.ws = ws
    ws.onopen = () => ws.send(JSON.stringify({ type: "hello", ticket: this.ticket, sampleRate: this.playCtx.sampleRate }))
    ws.onmessage = (e) => (typeof e.data === "string" ? this.onFrame(JSON.parse(e.data) as Frame) : this.onAudio(e.data as ArrayBuffer))
    ws.onclose = () => {
      this.stopCapture()
      if (this.over) return // let the closing words finish; the end screen follows them
      this.stopPlayback()
      if (this.detached) return
      if (this.state.status === "live" || this.state.status === "connecting") this.set({ status: "dropped", phase: null })
    }
    ws.onerror = () => {
      if (this.state.status === "connecting") this.set({ status: "failed", error: "Couldn't reach the interviewer. Check your connection and try again." })
    }
  }

  private startCapture() {
    if (!this.mic.stream) {
      this.set({ muted: true }) // typed answers only
      return
    }
    const node = new AudioWorkletNode(this.playCtx, "pcm-capture")
    node.port.onmessage = (e) => {
      if (this.ws?.readyState === WebSocket.OPEN && !this.state.muted) this.ws.send(e.data as ArrayBuffer)
    }
    this.playCtx.createMediaStreamSource(this.mic.stream).connect(node)
    this.worklet = node
  }

  private stopCapture() {
    this.worklet?.disconnect()
    this.worklet = null
  }

  private onFrame(f: Frame) {
    switch (f.type) {
      case "ready":
        this.replyRate = (f.sampleRate as number) || 24000
        this.set({ status: "live", limitMs: f.limitMs as number, remainingMs: f.remainingMs as number })
        this.startCapture()
        break
      case "state": {
        const v = f.value as string
        if (v === "queued") this.set({ phase: "queued", queuePosition: (f.position as number) ?? 0 })
        else if (v === "listening" || v === "thinking" || v === "speaking") this.set({ phase: v })
        break
      }
      case "caption":
        this.caption(f.role as "interviewer" | "candidate", f.turn as number, f.text as string, !!f.final)
        break
      case "stop_playback":
        this.ignoreUpTo = Math.max(this.ignoreUpTo, f.turn as number)
        this.stopPlayback()
        break
      case "time":
        this.set({ remainingMs: f.remainingMs as number })
        break
      case "notice":
        this.set({ notice: f.kind as CallState["notice"] })
        break
      case "event": {
        const ev: EngineEvent = { at: f.at as number, kind: f.kind as string, data: (f.data as Record<string, unknown>) ?? null, seen: performance.now() }
        this.set({ events: [...this.state.events.slice(-399), ev] })
        break
      }
      case "suggest_tool":
        this.set({ suggested: f.name as string })
        break
      case "artifact_saved":
        this.set({ saved: { ...this.state.saved, [f.tool as string]: f.version as number } })
        break
      case "error":
        this.set({ error: f.message as string })
        break
      case "ended": {
        this.over = true
        // Let the closing words finish playing before showing the end screen.
        const wait = Math.max(0, (this.nextTime - this.playCtx.currentTime) * 1000)
        this.set({ endReason: f.reason as string, phase: null })
        setTimeout(() => this.set({ status: "ended" }), wait + 300)
        break
      }
    }
  }

  private caption(role: Line["role"], turn: number, text: string, final: boolean) {
    const key = `${role}-${turn}`
    const lines = this.state.lines.slice()
    const i = lines.findIndex((l) => l.key === key)
    const line: Line = { key, role, text, final }
    if (i >= 0) lines[i] = line
    else lines.push(line)
    this.set({ lines })
  }

  private onAudio(buf: ArrayBuffer) {
    if (buf.byteLength < 6) return
    const turn = new DataView(buf).getUint32(0)
    if (turn <= this.ignoreUpTo) return
    const pcm = new Int16Array(buf.slice(4))
    const data = new Float32Array(pcm.length)
    for (let i = 0; i < pcm.length; i++) data[i] = pcm[i] / 32768
    const ab = this.playCtx.createBuffer(1, data.length, this.replyRate)
    ab.copyToChannel(data, 0)
    const src = this.playCtx.createBufferSource()
    src.buffer = ab
    src.connect(this.out)
    const startAt = Math.max(this.playCtx.currentTime + 0.02, this.nextTime)
    src.start(startAt)
    this.nextTime = startAt + ab.duration
    this.sources.add(src)
    src.onended = () => this.sources.delete(src)
  }

  /** Drops everything queued for the speaker, at once. */
  private stopPlayback() {
    this.sources.forEach((s) => {
      try {
        s.stop()
      } catch {
        // already ended
      }
    })
    this.sources.clear()
    this.nextTime = 0
  }

  // --- what the person can do ---
  private send(f: Frame) {
    if (this.ws?.readyState === WebSocket.OPEN) this.ws.send(JSON.stringify(f))
  }
  answerDone = () => this.send({ type: "answer_done" })
  hold = () => this.send({ type: "hold" })
  end = () => this.send({ type: "end" })
  tool = (name: string) => this.send({ type: "tool", name })
  typed(text: string) {
    const t = text.trim()
    if (!t) return false
    this.send({ type: "text", text: t }) // the server answers with the caption, so it is shown once
    return true
  }
  setMuted(on: boolean) {
    this.send({ type: "mute", on })
    this.set({ muted: on })
  }
  saveArtifact(tool: "notes" | "code" | "board", version: number, content: unknown) {
    this.send({ type: "artifact", tool, version, content })
  }
  dismissNotice = () => this.set({ notice: null })
  dismissSuggestion = () => this.set({ suggested: null })
  clearError = () => this.set({ error: null })

  /** Lets go of the connection but keeps the microphone, so a reconnect doesn't ask for it again. */
  detach() {
    this.detached = true
    this.stopCapture()
    this.stopPlayback()
    this.ws?.close()
    this.ws = null
  }

  /** Leaves the call. Without end() the interview stays open and can be resumed. */
  close() {
    const wasDetached = this.detached
    this.detach()
    if (!wasDetached) this.mic.stop()
  }
}
