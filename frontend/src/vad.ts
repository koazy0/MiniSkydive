export type VoiceEvent = { type: 'start' | 'partial' | 'final' | 'chunk'; pcm?: Int16Array }

export class Detector {
  private frames: Int16Array[] = []
  private silent = 0
  private loud = 0
  private speaking = false
  private last = 0
  private count = 0

  feed(frame: Int16Array, stream = false): VoiceEvent | undefined {
    if (frame.length !== 480) throw Error('Invalid PCM16 frame')
    let energy = 0
    for (const v of frame) energy += v * v
    const active = energy / frame.length > 32768 ** 2 * 1e-5
    this.frames.push(frame)
    if (!this.speaking) {
      if (this.frames.length > 6) this.frames.shift()
      this.loud = active ? this.loud + 1 : 0
      if (this.loud < 3) return
      this.speaking = true
      if (stream) {
        const pcm = new Int16Array(this.frames.length * 480)
        this.frames.forEach((f, i) => pcm.set(f, i * 480))
        return { type: 'start', pcm }
      }
      return { type: 'start' }
    }
    this.silent = active ? 0 : this.silent + 1
    const n = this.frames.length
    const final = this.silent >= 10 || n >= 1000
    if (stream && !final) return { type: 'chunk', pcm: frame }
    if (!final && (n < 10 || n - this.last < 9 || this.count >= 5 || this.silent > 0)) return
    const pcm = new Int16Array(n * 480)
    this.frames.forEach((f, i) => pcm.set(f, i * 480))
    this.last = n
    this.count++
    if (final) {
      this.frames = []
      this.last = this.count = this.loud = this.silent = 0
      this.speaking = false
    }
    return { type: final ? 'final' : 'partial', pcm: stream ? frame : pcm }
  }
}
