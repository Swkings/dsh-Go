import { CircleAlert, Ellipsis, Flag, Pause } from "lucide"
import { tr } from "./i18n"
import { maskSecrets } from "./privacy"
import { type Goal, type GoalDraft, watchGoal } from "./tools/taskGoal"
import { button, el, icon, modal } from "./ui"
import "./tools/tasks.css"
import "./goalDock.css"

export class GoalDock {
  readonly root = button("", undefined, "goal-dock")
  private id = ""
  private scope = ""
  private hidden = false
  private drafts = new Map<string, GoalDraft>()
  private stop?: () => void
  private sheet?: HTMLDialogElement

  constructor() {
    this.root.hidden = true
    this.root.setAttribute("aria-haspopup", "dialog")
  }

  bind(id: string, scope: string) {
    if (this.id === id && this.scope === scope) return
    this.close()
    if (!id || !scope) return
    this.id = id
    this.scope = scope
    document.addEventListener("visibilitychange", this.sync)
    this.sync()
  }

  close() {
    document.removeEventListener("visibilitychange", this.sync)
    this.id = this.scope = ""
    this.stopWatch()
    this.drafts.clear()
  }

  setHidden(hidden: boolean) {
    if (this.hidden === hidden) return
    this.hidden = hidden
    this.sync()
  }

  relabel() {
    this.stopWatch()
    this.sync()
  }

  private stopWatch() {
    this.stop?.()
    this.stop = undefined
    this.root.onclick = null
    const sheet = this.sheet
    this.sheet = undefined
    sheet?.close()
    this.update(null)
  }

  private sync = () => {
    if (!this.scope || document.hidden || (this.hidden && !this.sheet?.open)) {
      this.stopWatch()
      return
    }
    if (this.stop) {
      this.root.hidden = this.hidden || !this.root.firstChild
      return
    }
    // The bar and its sheet share one observer, including activation-only changes.
    const section = el("section")
    const stop = watchGoal(section, this.id, this.drafts, {
      scope: this.scope,
      update: goal => this.update(goal),
    })
    this.stop = stop
    this.root.onclick = () => {
      if (this.stop !== stop || this.root.hidden || this.sheet) return
      const sheet = (this.sheet = modal(tr("会话目标")))
      sheet.classList.add("goal-sheet")
      sheet.append(section)
      sheet.addEventListener("close", () => {
        if (this.sheet !== sheet) return
        this.sheet = undefined
        section.remove()
        this.sync()
      })
      sheet.showModal()
    }
  }

  private update(goal: Goal | null) {
    const root = this.root
    root.hidden = this.hidden || !goal
    if (!goal) {
      root.replaceChildren()
      root.removeAttribute("aria-label")
      delete root.dataset.state
      this.sheet?.close()
      return
    }
    const headline =
      maskSecrets(goal.objective)
        .split("\n")
        .find(line => line.trim())
        ?.trim() ?? ""
    const blocked = goal.phase === "blocked"
    const paused = goal.phase === "paused" || (goal.phase === "active" && goal.activation === "disarmed")
    const status = blocked ? tr("受阻") : paused ? tr("已暂停") : ""
    root.dataset.state = paused ? "paused" : goal.phase
    root.setAttribute("aria-label", tr("目标操作，{0}，{1}", headline, status || tr("进行中")))
    root.replaceChildren(
      icon(blocked ? CircleAlert : paused ? Pause : Flag, 16),
      el("strong", "", tr("目标")),
      el("span", "truncate", headline),
    )
    if (status) root.append(el("strong", "", status))
    root.append(icon(Ellipsis, 16))
  }
}
