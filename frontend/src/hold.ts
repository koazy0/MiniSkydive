// 16 kHz, 30 ms per block. A held key defines a single utterance, even
// when there are pauses. Never submit silence or a truncated command.
export class HeldSegment {
  private frames: Int16Array[] = []
  private voiced = 0
  add(frame: Int16Array) {
    if (frame.length !== 480 || this.frames.length >= 1000) return false
    let energy = 0
    for (const v of frame) energy += v * v
    if (energy / frame.length > 32768 ** 2 * 1e-5) this.voiced++
    this.frames.push(frame)
    return true
  }
  finish() {
    const frames = this.frames
    this.frames = []
    if (this.voiced < 3 || frames.length < 4) return
    const pcm = new Int16Array(frames.length * 480)
    frames.forEach((frame, i) => pcm.set(frame, i * 480))
    return pcm
  }
}
