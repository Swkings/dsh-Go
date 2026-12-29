import { ChevronRight, ListCollapse } from "lucide"
import type { Message, ChatEvent } from "./api"
import { chatPreference } from "./chatPreference"
import { tr } from "./i18n"
import { button } from "./ui"

const preference = "dsh-go.fold-completed-turns"

export function turnProcessSwitch(dialog: HTMLDialogElement) {
  return chatPreference(
    dialog,
    preference,
    button(tr("完成后收起过程"), ListCollapse, "turn-process-switch"),
    tr("思考与工具调用收成一行"),
    tr("无法确认过程折叠设置已保存，请重试。"),
    () => {
      for (const root of document.querySelectorAll(".history")) root.dispatchEvent(new Event("turn-preference"))
    },
  )
}

type Edge = NonNullable<ChatEvent["turns"]>[number]

// A partial page or an interrupted turn is never proof of completion.
function* pieces(edges: Edge[], records: Message[]) {
  let start: Edge | undefined
  let cursor = 0
  for (const edge of edges) {
    if (edge.start) {
      start = edge
      continue
    }
    if (start && start.turn > 0 && start.turn === edge.turn && edge.completed) {
      while (cursor < records.length && records[cursor].seq <= start.seq) cursor++
      let part: Message[] = []
      while (cursor < records.length && records[cursor].seq < edge.seq) {
        const row = records[cursor++]
        if (row.role === "user") {
          if (part.length) yield part
          part = []
        } else if (row.role === "assistant" || row.role === "tool") part.push(row)
      }
      if (part.length) yield part
    }
    start = undefined
  }
}

export class TurnProcesses {
  edges: Edge[] = []
  private expanded = new Set<number>()
  private owners = new Map<HTMLElement, HTMLButtonElement>()
  constructor(private root: HTMLElement) {}

  reset() {
    this.edges = []
    this.expanded.clear()
    this.owners.clear()
  }

  anchor(row: HTMLElement) {
    return row.classList.contains("turn-hidden") ? this.owners.get(row) ?? row : row
  }

  reveal(row: HTMLElement) {
    if (row.classList.contains("turn-hidden")) this.owners.get(row)?.click()
  }

  rebuild(records: Message[]) {
    for (const [target, toggle] of this.owners) {
      target.classList.remove("turn-hidden")
      toggle.remove()
    }
    this.owners.clear()
    if (!this.edges.length || localStorage.getItem(preference) === "false") return
    const rows = new Map<number, HTMLElement>()
    for (const row of this.root.querySelectorAll<HTMLElement>(":scope > .message"))
      rows.set(Number(row.dataset.seq), row)
    for (const part of pieces(this.edges, records)) this.group(part, rows)
  }

  private group(part: Message[], rows: Map<number, HTMLElement>) {
    const key = part[0].seq
    // A hidden reasoning-only row must not displace the last visible answer.
    part = part.filter(
      m => m.role !== "assistant" || m.text.trim() || !rows.get(m.seq)?.querySelector(":scope > details[hidden]"),
    )
    const explicit = part.some(m => m.finalAnswer && m.text.trim())
    let tools = 0,
      messages = 0,
      thoughts = 0
    const targets: HTMLElement[] = []
    for (const message of part) {
      const row = rows.get(message.seq)
      if (!row || row.hidden) continue
      const details = row.querySelector<HTMLElement>(":scope > details:not([hidden])")
      if (message.role === "tool") {
        if (message.toolStart) tools++
        // Native cards are independent from the tool log and stay visible.
        if (details) {
          const grouped = row.firstElementChild?.classList.contains("tool-group")
          targets.push(grouped || row.children.length === 1 ? row : details)
        }
      } else if (message.text.trim() && (explicit ? message.finalAnswer : message === part.at(-1))) {
        if (details) {
          thoughts++
          targets.push(details)
        }
      } else {
        if (message.text.trim()) messages++
        if (details) thoughts++
        targets.push(row)
      }
    }
    if (!targets.length || (!tools && !messages && targets.length <= 1)) return
    const labels = [tr("已完成")]
    if (tools) labels.push(tr("{0} 次工具调用", tools))
    if (messages) labels.push(tr("{0} 条消息", messages))
    if (!tools && !messages) labels.push(tr("{0} 段思考", thoughts))
    const toggle = button(labels.join(" · "), ChevronRight, "turn-process")
    const show = (open: boolean) => {
      toggle.setAttribute("aria-expanded", String(open))
      for (const target of targets) target.classList.toggle("turn-hidden", !open)
    }
    toggle.onclick = () => {
      if (!this.expanded.delete(key)) this.expanded.add(key)
      show(this.expanded.has(key))
    }
    targets[0].closest(".message")!.before(toggle)
    for (const target of targets) this.owners.set(target, toggle)
    show(this.expanded.has(key))
  }
}
