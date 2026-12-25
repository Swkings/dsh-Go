import { api } from "./api"
import { tr, translatedLabels } from "./i18n"
import { maskSecrets } from "./privacy"
import { button, el, errorText } from "./ui"

type Action = "start" | "resume" | "status" | "cancel"
type Outcome = "idle" | "unsupported" | "handled" | "retain"
const labels = translatedLabels({
  running: "正在压缩上下文…",
  cancelling: "正在取消压缩，等待主机确认…",
  succeeded: "已完成",
  failed: "没能完成压缩，请再试一次",
  cancelled: "已取消压缩",
  interrupted: "上次结果未确认，请先查看对话",
  "dsh/compaction-storage": "无法保存压缩请求，未提交",
  "dsh/command-busy": "正在忙，稍后再压缩",
  "dsh/command-rejected": "主机拒绝了此指令。",
})

// Only the Go service knows the device pair and durable operation ID. A
// hidden or disconnected view stops observing without cancelling the Host.
export class Compaction {
  readonly root = el("div", "compact-status")
  private timer?: number
  private id = ""
  private scope = ""
  private version = 0
  private active = false
  private checking?: Promise<Outcome>

  constructor() {
    this.root.setAttribute("role", "status")
  }

  bind(id: string, scope: string) {
    if (this.id === id && this.scope === scope) return
    this.pause()
    this.id = id
    this.scope = scope
    this.root.replaceChildren()
  }

  pause() {
    clearTimeout(this.timer)
    this.version++
    this.active = false
    this.checking = undefined
  }

  resume() {
    if (this.active || !this.scope) return
    this.active = true
    void this.step("resume")
  }

  async start(): Promise<Outcome> {
    if (!this.scope) return "unsupported"
    const version = this.version
    // A restored operation owns the slot. Never submit another request
    // while the first foreground check is still resolving.
    if (this.checking) {
      const restored = await this.checking
      if (restored !== "idle") return restored
    }
    if (this.version !== version || !this.active) return "retain"
    return this.step("start")
  }

  private step(action: Action) {
    clearTimeout(this.timer)
    const version = ++this.version
    const check = this.query(version, action).finally(() => {
      if (this.version === version) this.checking = undefined
    })
    this.checking = check
    return check
  }

  private async query(version: number, action: Action): Promise<Outcome> {
    const { id, scope } = this
    if (action === "cancel") this.show(labels.cancelling)
    if (action === "start") this.show(tr("正在等待主机确认…"))
    try {
      const result = await api.compaction(id, scope, action)
      if (this.version !== version) return "retain"
      const { state, message, pending } = result
      if (state === "unsupported" || state === "idle") {
        this.root.replaceChildren()
        return state
      }
      if (state === "running" || state === "cancelling") {
        this.show(labels[state], state === "running" ? "cancel" : undefined)
        this.timer = window.setTimeout(() => void this.step("status"), 2000)
      } else if (state === "unconfirmed") {
        this.show(
          pending ? tr("暂时无法确认压缩状态") : tr("上次结果未确认，请先查看对话"),
          pending ? "resume" : "dismiss",
        )
      } else {
        this.show(maskSecrets(message || labels[state]), "dismiss")
      }
    } catch (e) {
      if (version !== this.version) return "retain"
      const code = errorText(e)
      if (code === "dsh/disconnected") this.root.replaceChildren()
      else if (code === "dsh/compaction-storage" && action !== "start")
        this.show(tr("暂时无法确认压缩状态"), "resume")
      else this.show(labels[code] || tr("暂时无法确认压缩状态"), "dismiss")
      return "retain"
    }
    return "handled"
  }

  private show(text: string, action?: "cancel" | "resume" | "dismiss") {
    this.root.replaceChildren(el("span", "", text))
    if (!action) return
    const b = button(action === "cancel" ? tr("取消") : action === "resume" ? tr("恢复") : tr("关闭"))
    b.onclick = () => {
      // A slow status poll must not disable cancellation of the visible operation.
      if (!this.root.contains(b) || !this.active) return
      if (action === "dismiss") this.root.replaceChildren()
      else {
        if (action === "resume") this.show(tr("正在等待主机确认…"))
        void this.step(action)
      }
    }
    this.root.append(b)
  }
}
