// Native lifecycle callbacks handle replay seeks, replaced rows and invalid cards
// that never reach the document. Registration stays lazy for non-DOM imports.
const tag = "dsh-card-timer"

interface TimerHost extends HTMLElement {
  draw(now: number): number
  refresh(): void
  dispose(): void
}

function registerHost() {
  class Timer extends HTMLElement implements TimerHost {
    draw!: (now: number) => number
    private lifetime?: AbortController
    private timeout?: number
    private screen?: IntersectionObserver
    private gate?: MutationObserver
    private visible = true
    private away = false

    connectedCallback() {
      this.lifetime = new AbortController()
      const { signal } = this.lifetime
      this.away = false
      document.addEventListener("visibilitychange", this.refresh, { signal })
      window.addEventListener("pagehide", this.page, { signal })
      window.addEventListener("pageshow", this.page, { signal })
      if (typeof IntersectionObserver !== "undefined") {
        this.visible = false
        this.screen = new IntersectionObserver(
          entries => {
            if (signal.aborted) return
            this.visible = entries[entries.length - 1].intersectionRatio >= 0.5
            this.refresh()
          },
          { threshold: 0.5 },
        )
        this.screen.observe(this)
      }
      this.refresh()
    }

    private page = (event: Event) => {
      this.away = event.type === "pagehide"
      this.refresh()
    }

    refresh = () => {
      clearTimeout(this.timeout)
      this.gate?.disconnect()
      if (!this.lifetime || this.away || document.hidden) return
      const hidden = this.closest("[hidden],[inert]")
      if (hidden) {
        // An inert app during reconnection can become usable without changing its geometry.
        this.gate ??= new MutationObserver(this.refresh)
        this.gate.observe(hidden, { attributeFilter: ["hidden", "inert"] })
        return
      }
      const wait = this.draw(Date.now())
      if (this.visible && wait > 0) this.timeout = window.setTimeout(this.refresh, wait)
    }

    dispose() {
      clearTimeout(this.timeout)
      this.lifetime?.abort()
      this.lifetime = undefined
      this.screen?.disconnect()
      this.gate?.disconnect()
    }

    disconnectedCallback() {
      this.dispose()
    }
  }
  customElements.define(tag, Timer)
}

export function timerHost() {
  if (!customElements.get(tag)) registerHost()
  return document.createElement(tag) as TimerHost
}

// A suspended history can still be attached while the next snapshot loads.
export function disposeTimers(root: Element) {
  for (const timer of root.querySelectorAll<TimerHost>(tag)) timer.dispose()
}
