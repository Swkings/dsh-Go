import { CircleCheck, CircleX, Loader } from "lucide"
import type { Message } from "./api"
import { tr } from "./i18n"
import { maskSecrets } from "./privacy"
import { el, icon } from "./ui"

type Result = { kind: string; text: string }
type Notice = {
  row?: HTMLElement
  label?: string
  outcome?: Result
}

// A command has a sequence only when its run is in the loaded history.
// Keep a done from a newer page until its matching run is loaded.
export class CommandLog {
  private items = new Map<string, Notice>()

  clear() {
    this.items.clear()
  }

  private notice(id: string) {
    let item = this.items.get(id)
    if (!item) {
      item = {}
      this.items.set(id, item)
    }
    return item
  }

  record(message: Message) {
    const item = this.notice(message.commandId!)
    if (message.commandKind) {
      item.outcome = { kind: message.commandKind, text: message.text }
      this.update(item)
      return
    }
    // An early RPC result may have created a provisional row at the end.
    item.row?.remove()
    item.label = message.text
    item.row = el("article", "message command")
    item.row.dataset.seq = String(message.seq)
    this.update(item)
    return item.row
  }

  acknowledge(root: HTMLElement, name: string, result: Result & { commandId: string }) {
    const item = this.notice(result.commandId)
    item.outcome ??= result
    if (!item.row) {
      item.label = "/" + name
      item.row = el("article", "message command")
      root.append(item.row)
    }
    this.update(item)
  }

  private update({ row, label, outcome }: Notice) {
    if (!row) return
    const success = outcome?.kind === "success"
    const status = outcome ? (success ? tr("已完成") : tr("执行失败")) : tr("正在运行…")
    const glyph = icon(outcome ? (success ? CircleCheck : CircleX) : Loader, 16)
    row.classList.toggle("failed", !!outcome && !success)
    const title = el("div")
    title.append(glyph, el("code", "", maskSecrets(label!)), el("small", "", status))
    row.replaceChildren(title)
    if (outcome?.text) row.append(el("div", "plain", maskSecrets(outcome.text)))
  }
}
