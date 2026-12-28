import { tr } from "./i18n"
import { el, setIconTitle } from "./ui"
import "./turnDelivery.css"

export type SendMode = "steer" | "queue" | "interrupt"

export class TurnDelivery {
  readonly root = el("div", "turn-delivery")
  readonly select = el("select", "send-mode")
  private hint = el("small", "muted")
  private running = false
  private waiting = false
  private canAnswer = false
  private chosen?: SendMode

  constructor(
    private submit: HTMLButtonElement,
    changed: () => void,
  ) {
    this.root.hidden = true
    this.root.append(this.select, this.hint)
    this.select.onchange = () => {
      this.chosen = this.select.value === "answer" ? undefined : (this.select.value as SendMode)
      this.describe()
      changed()
    }
  }

  // Default delivery follows the current question. A deliberate steer,
  // queue or interrupt stays a message even if pending requests change.
  get mode(): SendMode | "answer" {
    return this.chosen ?? (this.canAnswer ? "answer" : "steer")
  }

  reset() {
    this.chosen = undefined
    this.describe()
  }

  show(running: boolean, waiting: boolean, canAnswer: boolean) {
    if (running === this.running && waiting === this.waiting && canAnswer === this.canAnswer) return
    this.running = running
    this.waiting = waiting
    this.canAnswer = canAnswer
    if (!running) this.chosen = undefined
    this.relabel()
  }

  relabel() {
    this.root.hidden = !this.running && !this.waiting
    this.select.hidden = !this.running
    this.select.setAttribute("aria-label", tr("发送方式"))
    this.select.replaceChildren(
      ...(this.canAnswer ? [new Option(tr("回答问题"), "answer")] : []),
      new Option(tr("插话"), "steer"),
      new Option(tr("排队"), "queue"),
      new Option(tr("中断并发送"), "interrupt"),
    )
    this.describe()
  }

  private describe() {
    this.select.value = this.mode
    if (!this.running && this.mode !== "answer") {
      this.hint.textContent = tr("发送新消息")
      setIconTitle(this.submit, tr("发送"))
      return
    }
    const hint = {
      answer: tr("发送文字将回答待答问题"),
      steer: tr("不打断，AI 下一步会看到"),
      queue: tr("本轮结束后发送"),
      interrupt: tr("停下当前任务，先处理这条"),
    }
    this.hint.textContent = hint[this.mode]
    setIconTitle(this.submit, this.select.selectedOptions[0].text)
  }
}
