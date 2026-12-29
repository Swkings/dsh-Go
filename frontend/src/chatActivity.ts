import { locale, tr } from "./i18n"
import { OutputRate, type RunPulse } from "./runPulse"
import { el } from "./ui"
import "./chatActivity.css"

type Work = Exclude<RunPulse["kind"], "usage"> | "waiting"

function title(kind: Work | "compaction" | "question" | "approval") {
  switch (kind) {
    case "compaction":
      return tr("正在压缩上下文…")
    case "question":
      return tr("等待回答")
    case "approval":
      return tr("等待确认")
    case "thinking":
      return tr("正在思考…")
    case "writing":
      return tr("正在生成…")
    case "tool":
      return tr("正在调用工具…")
    case "retry":
      return tr("正在重试…")
    case "waiting":
      return tr("正在运行…")
  }
}

export class ChatActivity {
  private root = el("span", "run-activity")
  private tail = el("span", "run-tail")
  private label = el("span", "truncate")
  private speed = el("small")
  private clock = el("small")
  private meter = new OutputRate()
  private work: Work = "waiting"
  private request?: "question" | "approval"
  private compacting = false
  private started?: number
  private timer?: number
  private hidden = false
  private suspended = false

  constructor(private status: HTMLElement) {
    this.tail.setAttribute("aria-hidden", "true")
    this.tail.append(el("i"))
    // Keep the changing numbers out of the live status announcements.
    const stats = el("span", "run-activity")
    stats.setAttribute("aria-live", "off")
    stats.append(this.speed, this.clock)
    this.root.append(this.tail, this.label, stats)
  }

  setRunning(running: boolean) {
    if (running && this.started !== undefined && this.status.contains(this.root)) return
    if (running) {
      this.started ??= performance.now()
      document.addEventListener("visibilitychange", this.visibility)
    } else {
      document.removeEventListener("visibilitychange", this.visibility)
      this.started = undefined
      this.compacting = false
      this.request = undefined
      this.work = "waiting"
      this.meter = new OutputRate()
    }
    this.status.replaceChildren()
    this.visibility()
  }

  setHidden(hidden: boolean, whale = false, tokens = false) {
    this.hidden = hidden
    this.tail.hidden = whale
    this.speed.hidden = tokens
    this.visibility()
  }

  observe(pulse: RunPulse) {
    this.meter.add(pulse, performance.now())
    if (pulse.kind === "usage" || pulse.kind === this.work) return
    this.work = pulse.kind
    this.relabel()
  }

  compact(active: boolean) {
    this.compacting = active
    this.relabel()
  }

  pending(request?: "approval" | "question") {
    if (this.request === request) return
    this.request = request
    this.relabel()
  }

  idle(tool: boolean) {
    this.work = tool ? "tool" : "waiting"
    this.relabel()
  }

  suspend(value: boolean) {
    this.suspended = value
    this.visibility()
  }

  // Other writers own errors and the retry button. Never restore the strip
  // over a newer status when a preference or the page visibility changes.
  private visibility = () => {
    if (this.hidden || this.suspended || this.started === undefined || document.hidden) {
      this.root.remove()
      this.stop()
      return
    }
    if (!this.status.hasChildNodes()) this.status.append(this.root)
    if (!this.status.contains(this.root)) return
    this.relabel()
    if (this.timer === undefined) this.timer = window.setInterval(this.tick, 250)
  }

  private stop() {
    window.clearInterval(this.timer)
    this.timer = undefined
  }

  relabel() {
    if (this.started === undefined || this.suspended || this.hidden || document.hidden) return
    const next = title(this.compacting ? "compaction" : (this.request ?? this.work))
    if (this.label.textContent !== next) this.label.textContent = next
    this.tick()
  }

  private tick = () => {
    if (!this.status.contains(this.root) || this.started === undefined) return this.stop()
    const now = performance.now()
    this.meter.tick(now)
    const level = this.request ? 0 : this.meter.level
    if (String(level) !== this.tail.dataset.level) this.tail.dataset.level = String(level)
    const seconds = Math.floor((now - this.started) / 1000)
    const elapsed = seconds > 0 ? Math.floor(seconds / 60) + ":" + String(seconds % 60).padStart(2, "0") : ""
    if (elapsed !== this.clock.textContent) this.clock.textContent = elapsed
    const rate = this.request || this.compacting || this.speed.hidden ? 0 : this.meter.rate
    const estimate = rate
      ? "≈" + tr("{0} tokens/秒", rate.toLocaleString(locale(), { maximumFractionDigits: 1 }))
      : ""
    if (this.speed.textContent !== estimate) this.speed.textContent = estimate
  }
}
