import {
  TranslationLimits,
  TranslateReasoning,
} from "../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { TranslationLimits as Limits } from "../bindings/github.com/Swkings/dsh-Go/internal/dsh/models"
import { locale, tr } from "./i18n"
import { maskSecrets } from "./privacy"
import { fragments, needsTranslation } from "./translationText"
import { button, el } from "./ui"

export class ThinkingBlock {
  readonly root = el("details")
  private content = el("div", "plain")
  private actions = el("div", "translation")
  private source = ""
  private live = false
  private limits?: Limits
  private target = ""
  private cache = new Map<string, string>()
  private active?: { cancel(): unknown }
  private enabled = false
  private failed = false

  constructor(
    private id: string,
    private scope: string,
    private hidden = false,
  ) {
    this.root.append(el("summary", "", tr("思考过程")), this.actions, this.content)
    if (scope && import.meta.env.MODE !== "ohos")
      this.root.ontoggle = () => {
        if (this.root.open) void this.probe()
        else this.stop()
      }
  }

  relabel() {
    this.root.querySelector("summary")!.textContent = tr("思考过程")
    if (this.root.open && this.root.ontoggle) void this.probe()
  }

  setHidden(hidden: boolean) {
    if (this.hidden === hidden) return
    this.hidden = hidden
    this.root.hidden = hidden || !this.source
    this.root.open = false
    this.stop()
  }

  pause() {
    if (!this.root.open && !this.active) return
    this.root.open = false
    this.stop()
  }

  dispose() {
    this.root.ontoggle = null
    if (this.active) this.stop()
  }

  private stop() {
    const current = this.active
    this.active = undefined
    void current?.cancel()
    this.enabled = this.failed = false
    this.limits = undefined
    this.actions.replaceChildren()
    this.content.textContent = this.hidden ? "" : this.source
  }

  update(source: string, live = false) {
    this.source = maskSecrets(source)
    this.live = live
    this.root.hidden = this.hidden || !source
    if (!live && this.root.open) queueMicrotask(() => this.render())
    else this.render()
    return this.root
  }

  matches(text: string) {
    return this.source === maskSecrets(text)
  }

  private async probe(retry = false) {
    this.stop()
    if (!this.root.isConnected || this.root.closest("[hidden], [inert]") || document.hidden) return
    const request = (this.active = TranslationLimits(this.id, this.scope))
    try {
      const limits = await request
      if (this.active !== request || !limits) return
      const language = limits.targetLanguage === "auto" ? locale() : limits.targetLanguage
      const target = limits.provider + " · " + language
      if (this.target !== target) this.cache.clear()
      else this.enabled = retry
      this.target = target
      this.limits = { ...limits, targetLanguage: language }
    } catch {
      if (this.active === request) this.failed = true
    } finally {
      if (this.active === request) {
        this.active = undefined
        this.render()
      }
    }
  }

  private render() {
    if (this.hidden) return
    this.actions.replaceChildren()
    this.content.textContent = this.source
    if (!this.root.open) return
    if (this.failed) {
      const retry = button(tr("重试"))
      retry.onclick = () => void this.probe(this.enabled)
      this.actions.append(el("span", "", tr("翻译暂不可用")), retry)
      return
    }
    const limits = this.limits
    if (!limits || (!this.enabled && !this.cache.size && !needsTranslation(this.source, limits.targetLanguage)))
      return
    const toggle = button(this.enabled ? tr("查看原文") : this.cache.size ? tr("查看译文") : tr("翻译"))
    toggle.onclick = () => {
      this.enabled = !this.enabled
      if (!this.enabled) {
        const request = this.active
        this.active = undefined
        void request?.cancel()
      }
      this.render()
    }
    this.actions.append(toggle, el("span", "", maskSecrets(this.target)))
    if (!this.enabled) return
    const parts = fragments(this.source, this.live, limits.maxTextChars)
    this.content.textContent = parts
      .map(part => (part.complete ? (this.cache.get(part.text) ?? part.text) : part.text) + part.suffix)
      .join("")
    const next = parts.find(p => p.complete && p.text.trim() && !this.cache.has(p.text))
    if (
      !this.active &&
      next &&
      this.root.isConnected &&
      !this.root.closest("[hidden], [inert]") &&
      !document.hidden
    )
      void this.translate(limits, next.text)
    if (this.active) this.actions.append(el("span", "", tr("翻译中…")))
  }

  private async translate(limits: Limits, text: string) {
    const request = (this.active = TranslateReasoning(
      this.id,
      this.scope,
      limits.provider,
      limits.targetLanguage,
      text,
    ))
    try {
      const result = await request
      if (this.active === request) this.cache.set(text, maskSecrets(result))
    } catch {
      if (this.active === request) this.failed = true
    } finally {
      if (this.active === request) {
        this.active = undefined
        this.render()
      }
    }
  }
}
