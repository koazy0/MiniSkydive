// One 30 ms audio frame per message. This worklet never outputs microphone audio.
class PCM16 extends AudioWorkletProcessor {
  constructor() {
    super()
    this.frame = new Int16Array(480)
    this.index = 0
    this.phase = 0
  }
  process(inputs) {
    const channel = inputs[0]?.[0]
    if (!channel) return true
    for (const sample of channel) {
      this.phase += 16000
      if (this.phase < sampleRate) continue
      this.phase -= sampleRate
      this.frame[this.index++] = Math.round(Math.max(-1, Math.min(1, sample)) * 32767)
      if (this.index === 480) {
        this.port.postMessage(this.frame, [this.frame.buffer])
        this.frame = new Int16Array(480)
        this.index = 0
      }
    }
    return true
  }
}
registerProcessor('miniskydive-pcm', PCM16)
