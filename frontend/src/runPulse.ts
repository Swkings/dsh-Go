export type RunPulse = {
  kind: "thinking" | "writing" | "tool" | "usage" | "retry"
  units?: number
  scale?: number
}

// Keep rate estimates separate from usage receipts. Only new, revision-checked
// deltas enter this window, never a restored draft or replayed history.
export class OutputRate {
  private samples: { at: number; units: number }[] = []
  private start = 0
  private sum = 0
  private scale = 1
  private changed?: number
  level = 1
  rate = 0

  add(pulse: RunPulse, now: number) {
    if (pulse.scale) this.scale = (this.scale + pulse.scale) / 2
    if (!pulse.units) return
    const last = this.samples.at(-1)
    if (!last || now - last.at > 1200) this.start = now
    this.samples.push({ at: now, units: pulse.units })
    this.sum += pulse.units
    this.tick(now)
  }

  tick(now: number) {
    const from = now - 2500
    let i = 0
    while (i < this.samples.length && this.samples[i].at < from) this.sum -= this.samples[i++].units
    if (i) this.samples.splice(0, i)
    const last = this.samples.at(-1)
    const span = Math.max(500, now - Math.max(this.start, from))
    this.rate = last && now - last.at <= 1200 ? (100 * this.sum * this.scale) / span : 0
    // Different entry and exit thresholds prevent flicker around 30 and 75.
    const target = !this.rate
      ? 1
      : this.rate >= (this.level === 4 ? 60 : 75)
        ? 4
        : this.rate >= (this.level >= 3 ? 24 : 30)
          ? 3
          : 2
    if (target !== this.level && (this.changed === undefined || now - this.changed >= 900)) {
      this.level = target
      this.changed = now
    }
    if (this.level === 1 && !this.rate) {
      this.samples.length = 0
      this.sum = 0
    }
  }
}
