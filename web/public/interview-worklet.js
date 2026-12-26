// Turns the microphone into 16-bit mono frames of 20 ms for the voice service. Runs on the audio thread.
class PcmCapture extends AudioWorkletProcessor {
  constructor() {
    super()
    this.size = Math.round(sampleRate / 50) // 20 ms
    this.buf = new Int16Array(this.size)
    this.n = 0
  }

  process(inputs) {
    const ch = inputs[0] && inputs[0][0]
    if (!ch) return true
    for (let i = 0; i < ch.length; i++) {
      const s = Math.max(-1, Math.min(1, ch[i]))
      this.buf[this.n++] = s < 0 ? s * 32768 : s * 32767
      if (this.n === this.size) {
        this.port.postMessage(this.buf.slice(0).buffer, [])
        this.n = 0
      }
    }
    return true
  }
}
registerProcessor("pcm-capture", PcmCapture)
