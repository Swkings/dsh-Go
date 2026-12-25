import { ChartNoAxesGantt } from "lucide"
import { tr } from "./i18n"
import { maskSecrets } from "./privacy"
import { button, el, icon, modal, notify } from "./ui"
import { commit, failure } from "./timelineActions"
import { editor } from "./timelineEditor"
import { percent, project, type Target, type View } from "./timelineData"
import { Pages, progress, type Action } from "./timelineView"
import "./timeline.css"

export class Timeline {
  readonly root = button("", undefined, "timeline-dock")
  private id = ""
  private scope = ""
  private generation = 0
  private running = false
  private editable = false
  private busy = false
  private view?: View
  private sheet?: HTMLDialogElement
  private pages?: Pages
  private editing?: ReturnType<typeof editor>
  private feedback = el("p", "timeline-feedback")

  constructor() {
    this.root.hidden = true
    this.root.onclick = () => this.open()
    this.feedback.setAttribute("role", "status")
  }

  reset() {
    this.generation++
    this.close()
    this.id = this.scope = ""
    this.editable = this.running = this.busy = false
    this.view = undefined
    this.root.hidden = true
    this.root.replaceChildren()
    this.root.removeAttribute("aria-label")
    this.feedback.textContent = ""
  }

  private close() {
    this.editing?.box.close()
    this.sheet?.close()
    this.sheet = this.pages = this.editing = undefined
  }

  update(id: string, scope: string, projection: unknown, editable: boolean) {
    const next = project(projection)
    if (!next || !id) {
      const stillRunning = id && (!this.id || (this.id === id && this.scope === scope)) && this.running
      this.reset()
      this.running = !!stillRunning
      return
    }
    if (this.id && (this.id !== id || this.scope !== scope)) this.reset()
    this.id = id
    this.scope = scope
    this.view = next
    this.editable = editable && !!scope
    this.render()
  }

  setRunning(running: boolean) {
    if (running === this.running) return
    this.running = running
    this.refresh()
  }

  relabel() {
    this.close()
    this.feedback.textContent = ""
    this.render()
  }

  private render() {
    const view = this.view
    if (!view) return
    const tree = view.active
    const now = tree ? maskSecrets(tree.working[0]?.title ?? tree.title) : ""
    const bar = this.root
    bar.hidden = false
    bar.replaceChildren(icon(ChartNoAxesGantt), el("strong", "", tr("时间线")), el("span", "truncate", now))
    let label = tr("时间线")
    if (tree) {
      const value = percent(tree.measure.progress)
      bar.append(progress(tree.measure), el("span", "", value))
      label = tr("时间线：{0}，完成 {1}", now, value)
    }
    bar.setAttribute("aria-label", label)
    this.refresh()
  }

  private refresh() {
    if (!this.view) return
    this.pages?.update(this.view, this.editable && !this.busy, this.running)
    this.editing?.update(this.view, this.editable, this.running)
  }

  private open() {
    if (!this.view || this.sheet?.open) return
    const sheet = (this.sheet = modal(tr("时间线")))
    sheet.className = "timeline-sheet"
    const pages = (this.pages = new Pages((mode, target) => this.change(mode, target)))
    sheet.append(this.feedback, pages.root)
    sheet.addEventListener("close", () => {
      if (this.sheet !== sheet) return
      this.editing?.box.close()
      this.sheet = this.pages = this.editing = undefined
    })
    this.refresh()
    sheet.showModal()
  }

  private change(mode: Action, target?: Target) {
    if (!this.sheet?.open || !this.view || !this.editable || this.busy || this.editing?.box.open) return
    const { id, scope, generation, view } = this
    const current = () => this.generation === generation && this.editable
    const change = (this.editing = editor(mode, target, view, async input => {
      if (!current() || this.busy) return
      this.busy = true
      this.feedback.textContent = tr("正在处理…")
      this.refresh()
      try {
        const result = await commit(id, scope, input, view, current)
        if (this.generation !== generation) return
        this.feedback.classList.toggle("problem", !!result.warning)
        this.feedback.textContent = result.text
        if (!this.sheet?.open) notify(result.text)
        if (result.tree) this.pages?.select(result.tree)
      } catch (error) {
        if (this.generation === generation && !change.box.open) {
          this.feedback.classList.add("problem")
          this.feedback.textContent = failure(error)
          if (!this.sheet?.open) notify(this.feedback.textContent)
        }
        throw error
      } finally {
        if (this.generation === generation) {
          if (this.feedback.textContent === tr("正在处理…")) this.feedback.textContent = ""
          this.busy = false
          this.refresh()
        }
      }
    }))
    change.update(view, this.editable, this.running)
    change.box.addEventListener("close", () => {
      if (this.editing === change) this.editing = undefined
    })
  }
}
