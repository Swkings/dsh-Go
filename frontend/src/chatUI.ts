import { subscribe } from "./api"
import type { ChatQuickActions, QuickText } from "./chatQuickActions"

const optional = [
  "reasoningDetails",
  "activityStrip",
  "whaleTail",
  "todoPill",
  "goalBar",
  "pluginCapsule",
] as const

export type HiddenChatUI = { turnFooter: boolean; tokenCount: boolean } & Partial<
  Record<(typeof optional)[number], boolean>
>

type ChatUIState = HiddenChatUI & { quickActions?: QuickText[] }
const visible: HiddenChatUI = { turnFooter: false, tokenCount: false }

export class ChatUI {
  private session = ""
  private scope = ""
  private hidden = visible
  private stop?: () => void

  constructor(
    private apply: (hidden: HiddenChatUI) => void,
    private quickActions?: ChatQuickActions,
  ) {}

  bind(sessionId: string, scope: string) {
    if (sessionId === this.session && scope === this.scope) return
    this.close()
    if (!sessionId || !scope) return
    this.session = sessionId
    this.scope = scope
    document.addEventListener("visibilitychange", this.refresh)
    this.refresh()
  }

  close() {
    document.removeEventListener("visibilitychange", this.refresh)
    this.stop?.()
    this.stop = undefined
    this.session = this.scope = ""
    this.update(visible)
  }

  private update(hidden: ChatUIState) {
    this.quickActions?.update(hidden.quickActions ?? [])
    const next: HiddenChatUI = {
      turnFooter: hidden.turnFooter === true,
      tokenCount: hidden.tokenCount === true,
    }
    for (const key of optional) if (hidden[key] === true) next[key] = true
    if (
      next.turnFooter === this.hidden.turnFooter &&
      next.tokenCount === this.hidden.tokenCount &&
      optional.every(key => next[key] === this.hidden[key])
    )
      return
    this.hidden = next
    this.apply(next)
  }

  // A background WebView needs neither a file subscription nor the fallback poll.
  private refresh = () => {
    this.stop?.()
    this.stop = undefined
    if (document.hidden) {
      this.quickActions?.update([])
      return
    }
    let active = true
    const finish = () => {
      if (active) this.update(visible)
      active = false
    }
    const off = subscribe<ChatUIState>(
      "chatUI",
      { sessionId: this.session, scope: this.scope },
      value => {
        if (active) this.update(value)
      },
      finish,
      undefined,
      finish,
    )
    this.stop = () => {
      active = false
      off()
    }
  }
}
