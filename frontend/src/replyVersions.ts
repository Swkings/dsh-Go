import { ChevronLeft, ChevronRight } from "lucide"
import type { Message } from "./api"
import { tr } from "./i18n"
import { el, iconButton, setIconTitle } from "./ui"
import "./replyVersions.css"

type Version = { sessionId: string; promptSeq: number }
export type ReplySelection = { versions: readonly Version[]; index: number; hasEdits: boolean }
export type ReplyTarget = Version & { afterReply: boolean }

// Only a closed turn has a fork point. Ignore partial model steps and never
// borrow the first visible answer for a prompt on a different history page.
export function replyAnchors(messages: readonly Message[]) {
  const replies = new Map<number, number>()
  let prompt: number | undefined
  for (const message of messages) {
    if (message.role === "user") prompt = message.seq
    if (prompt != null && message.role === "assistant" && message.forkSeq != null && message.text.trim())
      replies.set(prompt, message.seq)
  }
  return replies
}

function controls() {
  const root = el("div", "reply-versions")
  root.setAttribute("role", "group")
  const previous = iconButton("", ChevronLeft)
  const count = el("span")
  count.setAttribute("aria-hidden", "true")
  const next = iconButton("", ChevronRight)
  root.append(previous, count, next)
  return { root, previous, count, next }
}

export class ReplyVersions {
  private groups = new Map<number, ReturnType<typeof controls>>()

  constructor(
    private history: HTMLElement,
    private open: (target: ReplyTarget) => void,
  ) {}

  reset() {
    for (const group of this.groups.values()) group.root.remove()
    this.groups.clear()
  }

  update(messages: readonly Message[], selections: ReadonlyMap<number, ReplySelection>) {
    if (!selections.size) return this.reset()
    const replies = replyAnchors(messages)
    const rows = new Map<number, HTMLElement>()
    for (const row of this.history.querySelectorAll<HTMLElement>(":scope > .message[data-seq]"))
      rows.set(Number(row.dataset.seq), row)

    const active = new Map<number, ReturnType<typeof controls>>()
    for (const [prompt, { versions, index, hasEdits }] of selections) {
      if (versions.length < 2 || !versions[index] || !rows.get(prompt)?.classList.contains("user")) continue
      const reply = hasEdits ? undefined : replies.get(prompt)
      const seq = reply ?? prompt
      const actions = rows.get(seq)?.querySelector(":scope > .message-actions")
      if (!actions) continue
      // Keep keyboard focus when an unrelated message is appended.
      const group = this.groups.get(seq) ?? controls()
      active.set(seq, group)
      const { root, count, previous, next } = group
      if (root.parentElement !== actions) actions.prepend(root)
      count.textContent = index + 1 + "/" + versions.length
      root.setAttribute("aria-label", tr("回答版本 {0}/{1}", index + 1, versions.length))
      const arrow = (button: HTMLButtonElement, label: string, target: Version | undefined) => {
        setIconTitle(button, label)
        button.disabled = !target
        button.onclick = () => {
          if (!target || !root.isConnected || root.closest("[hidden], [inert]")) return
          this.open({ sessionId: target.sessionId, promptSeq: target.promptSeq, afterReply: reply != null })
        }
      }
      arrow(previous, tr("上一版回答"), versions[index - 1])
      arrow(next, tr("下一版回答"), versions[index + 1])
    }
    for (const [seq, group] of this.groups) if (!active.has(seq)) group.root.remove()
    this.groups = active
  }
}
