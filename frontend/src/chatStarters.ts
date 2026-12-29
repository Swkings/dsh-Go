import { api, subscribe } from "./api"
import { chatSuggestions, type ChatStarter } from "./chatSuggestions"

export class ChatStarters {
  private detach?: () => void

  constructor(
    private welcome: HTMLElement,
    private insert: (text: string, custom: boolean) => boolean | void,
  ) {}

  bind(sessionId: string, ready?: Promise<void>) {
    this.detach?.()
    this.detach = undefined
    if (sessionId) return

    let cards = chatSuggestions("dsh", text => this.insert(text, false))
    this.welcome.append(cards)
    if (!ready) {
      this.detach = () => cards.remove()
      return
    }

    // Host replacements can arrive before the draft is restored.
    cards.disabled = true
    void ready.then(() => {
      cards.disabled = false
    })
    let custom = false
    const render = (items: ChatStarter[]) => {
      if (!custom && !items.length) return
      custom = !!items.length
      const next = chatSuggestions("dsh", text => this.insert(text, custom), custom ? items : undefined)
      next.disabled = cards.disabled
      next.onchange = refresh
      cards.onchange = null
      cards.replaceWith(next)
      cards = next
    }

    let version = 0
    let stop: (() => void) | undefined
    const cancel = () => {
      version++
      stop?.()
      stop = undefined
    }
    const refresh = async () => {
      cancel()
      render([])
      if (cards.hidden || document.hidden) return
      const current = version
      const finish = () => {
        if (current === version) {
          version++
          render([])
        }
      }
      try {
        const connection = await api.promptConnection()
        if (current !== version || !connection) return
        stop = subscribe<ChatStarter[]>(
          "chatStarters",
          { connection },
          items => {
            if (current === version) render(items)
          },
          finish,
          undefined,
          finish,
        )
      } catch {
        finish()
      }
    }
    this.detach = () => {
      cancel()
      document.removeEventListener("visibilitychange", refresh)
      cards.onchange = null
      cards.remove()
    }
    cards.onchange = refresh
    document.addEventListener("visibilitychange", refresh)
    void refresh()
  }
}
