import { subscribe } from "./api"

export type HiddenChatUI = { turnFooter: boolean; tokenCount: boolean }

const visible = { turnFooter: false, tokenCount: false }

export class ChatUI {
  private session = ""
  private scope = ""
  private hidden = visible
  private stop?: () => void

  constructor(private apply: (hidden: HiddenChatUI) => void) {}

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

  private update(hidden: HiddenChatUI) {
    if (hidden.turnFooter === this.hidden.turnFooter && hidden.tokenCount === this.hidden.tokenCount) return
    this.hidden = hidden
    this.apply(hidden)
  }

  // A background WebView needs neither a file subscription nor the fallback poll.
  private refresh = () => {
    this.stop?.()
    this.stop = undefined
    if (document.hidden) return
    let active = true
    const finish = () => {
      if (active) this.update(visible)
      active = false
    }
    const off = subscribe<HiddenChatUI>(
      "chatUI",
      { sessionId: this.session, scope: this.scope },
      value => {
        if (active)
          this.update({ turnFooter: value.turnFooter === true, tokenCount: value.tokenCount === true })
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
