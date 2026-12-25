import { RotateCcw } from "lucide"
import { api, type Message } from "./api"
import { tr } from "./i18n"
import { button, errorText } from "./ui"

type LastFailure = {
  row: HTMLElement
  id: string
  seq: number
  status: (text: string) => void
}

// A control offer may arrive before the turn/end or while the inbox is being
// read. Only show the action when both streams point to the same failure.
export class Continuation {
  private scope = ""
  private ending?: number
  private latest?: LastFailure
  private action?: HTMLButtonElement
  private pending = false

  reset() {
    this.scope = ""
    this.ending = this.latest = undefined
    this.pending = false
    this.action?.remove()
    this.action = undefined
  }

  sync(
    root: HTMLElement,
    id: string,
    scope: string,
    idle: boolean,
    last: Message | undefined,
    status: (text: string) => void,
  ) {
    if (scope !== this.scope) this.reset()
    this.scope = scope
    const row =
      scope && idle && last?.role === "system"
        ? root.querySelector<HTMLElement>('[data-seq="' + last.seq + '"]')
        : null
    this.latest = row && last ? { row, id, seq: last.seq, status } : undefined
    this.render()
  }

  offer(scope: string, seq?: number | null) {
    if (!scope || scope !== this.scope) return
    this.ending = seq ?? undefined
    this.render()
  }

  private render() {
    this.action?.remove()
    this.action = undefined
    const failure = this.latest
    if (!failure || failure.seq !== this.ending) return
    const action = button(this.pending ? tr("正在等待主机确认…") : tr("重试此回合"), RotateCcw, "continue-turn")
    this.action = action
    action.disabled = this.pending
    action.onclick = async () => {
      if (this.pending || this.action !== action || !action.isConnected) return
      const { scope } = this
      this.pending = true
      this.render()
      try {
        await api.continueConversation(failure.id, scope, failure.seq)
        if (scope === this.scope && this.ending === failure.seq) this.ending = undefined
      } catch (error) {
        if (scope !== this.scope || this.ending !== failure.seq) return
        const reason = errorText(error)
        if (reason.includes("session/continuation-unknown")) {
          this.ending = undefined
          failure.status(tr("主机未确认重试结果，请先核对会话状态。"))
        } else if (reason.includes("session/continuation-expired") || reason.includes("dsh/disconnected")) {
          this.ending = undefined
          failure.status(tr("该回合已无法继续，请查看最新对话。"))
        } else failure.status(tr("主机拒绝重试此回合 · {0}", reason))
      } finally {
        if (this.scope === scope) {
          this.pending = false
          this.render()
        }
      }
    }
    failure.row.append(action)
  }
}
