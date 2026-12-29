import { restoreReplyEdits, setReplyCard, type ReplyState } from "./dshUIReply"
import { parseReply, replyChip, type UIReply } from "./dshUIReplyText"
import { maskSecrets } from "./privacy"
import { requestID } from "./requestID"

const replies = new WeakMap<Element, UIReply>()
const cards = new WeakMap<Element, string>()

export function markReply(row: HTMLElement, body: HTMLElement, text: string) {
  const reply = parseReply(text)
  if (!reply) return
  const label = replyChip(reply)
  if (!label) return
  body.classList.add("dsh-ui-reply-chip")
  body.title = text
  body.textContent = label
  replies.set(row, reply)
}

export function replyMessage(row: HTMLElement, body: HTMLElement, text: string, previous?: Element) {
  if (!text.trim()) return
  if (previous && cards.get(previous) === text && body.querySelector(".dsh-ui-reply"))
    restoreReplyEdits(previous, body)
  cards.set(row, text)
}

// Derive answers from the first subsequent user message. A nonempty assistant
// continuation closes an unanswered offer, but a tool result doesn't.
export function showReplies(root: Element, latest?: (row: HTMLElement) => ReplyState) {
  if (!root.querySelector(".dsh-ui-reply")) return
  let later: ReplyState | undefined
  for (let i = root.children.length - 1; i >= 0; i--) {
    const row = root.children[i] as HTMLElement
    if (row.classList.contains("user")) {
      const reply = replies.get(row)
      later = reply ? { mode: "answered", reply } : { mode: "expired" }
    } else if (cards.has(row)) {
      if (row.querySelector(".dsh-ui-reply")) {
        const state = later ?? latest?.(row) ?? { mode: "readonly" }
        for (const card of row.querySelectorAll(".dsh-ui-card")) setReplyCard(card, state)
      }
      later ??= { mode: "expired" }
    }
  }
}

export type SendReply = (id: string, scope: string, text: string, key: string) => Promise<boolean>
type Attempt = {
  seq: string
  scope: string
  source: string
  text: string
  key: string
  mode: "sending" | "answered" | "failed"
}

export class ReplyHistory {
  private attempt?: Attempt

  constructor(
    private root: HTMLElement,
    private repaint: () => void,
  ) {}

  sync(id: string, scope: string, idle: boolean, submit?: SendReply) {
    let current = false
    showReplies(this.root, row => {
      const source = cards.get(row)
      if (!source || !id || !scope || !submit) return { mode: "readonly" }
      current = true
      const seq = row.dataset.seq!
      const old = this.attempt
      if (old && (old.scope !== scope || old.seq !== seq || old.source !== source)) this.attempt = undefined
      const previous = this.attempt
      if (previous?.mode === "answered") return { mode: "answered", reply: parseReply(previous.text)! }
      if (previous?.mode === "sending") return { mode: "sending" }
      if (!idle) return { mode: "busy" }
      return {
        mode: previous ? "failed" : "live",
        send: async text => {
          if (
            this.root.inert ||
            !this.root.contains(row) ||
            row.closest("[hidden],[inert]") ||
            document.hidden ||
            maskSecrets(text) !== text ||
            !parseReply(text)
          )
            return
          // Retrying an identical unconfirmed reply uses the original host receipt.
          const key = previous?.text === text ? previous.key : requestID()
          const attempt: Attempt = { source, scope, seq, key, text, mode: "sending" }
          this.attempt = attempt
          this.repaint()
          try {
            const sent = await submit(id, scope, text, key)
            if (this.attempt !== attempt) return
            if (sent) attempt.mode = "answered"
            else this.attempt = previous
          } catch {
            if (this.attempt !== attempt) return
            attempt.mode = "failed"
          }
          this.repaint()
        },
      }
    })
    if (!current) this.attempt = undefined
  }
}
