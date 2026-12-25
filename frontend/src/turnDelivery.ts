import { tr } from "./i18n"
import { el, setIconTitle } from "./ui"
import "./turnDelivery.css"

export type SendMode = "steer" | "queue" | "interrupt"

export class TurnDelivery {
  readonly root = el("div", "turn-delivery")
  readonly select = el("select", "send-mode")
  private hint = el("small", "muted")

  constructor(private submit: HTMLButtonElement) {
    this.root.hidden = true
    this.root.append(this.select, this.hint)
    this.select.onchange = () => this.describe()
  }

  get mode(): SendMode {
    return this.select.value as SendMode
  }

  reset() {
    this.select.value = "steer"
    if (!this.root.hidden) this.describe()
  }

  show(running: boolean) {
    this.root.hidden = !running
    if (!running) {
      this.reset()
      setIconTitle(this.submit, tr("发送"))
      return
    }
    const mode = this.mode || "steer"
    this.select.setAttribute("aria-label", tr("发送方式"))
    this.select.replaceChildren(
      new Option(tr("插话"), "steer"),
      new Option(tr("排队"), "queue"),
      new Option(tr("中断并发送"), "interrupt"),
    )
    this.select.value = mode
    this.describe()
  }

  private describe() {
    const hint = {
      steer: tr("不打断，AI 下一步会看到"),
      queue: tr("本轮结束后发送"),
      interrupt: tr("停下当前任务，先处理这条"),
    }
    this.hint.textContent = hint[this.mode]
    setIconTitle(this.submit, this.select.selectedOptions[0].text)
  }
}
