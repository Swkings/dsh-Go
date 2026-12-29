import { CheckCircle2, ChevronDown, Circle, CircleDot, ListChecks } from "lucide"
import type { TodoItem } from "./api"
import { tr } from "./i18n"
import { maskSecrets } from "./privacy"
import { el, icon } from "./ui"
import "./todos.css"

export class TodoDock {
  readonly root = el("details", "todo-dock")
  private header = el("summary")
  private list = el("ol")
  private items: TodoItem[] = []
  private running = false
  private hidden = false

  constructor() {
    this.root.hidden = true
    this.root.append(this.header, this.list)
    this.root.ontoggle = () => {
      if (!this.root.open) return
      const current = this.list.querySelector<HTMLElement>("[aria-current]")
      if (current) this.list.scrollTop = current.offsetTop - (this.list.clientHeight - current.offsetHeight) / 2
    }
  }

  update(items: TodoItem[] = [], running = false) {
    this.items = items
    this.running = running
    this.relabel()
  }

  setHidden(hidden: boolean) {
    if (this.hidden === hidden) return
    this.hidden = hidden
    this.relabel()
  }

  relabel() {
    const { items, header, list } = this
    this.root.hidden = this.hidden || !items.length
    if (this.root.hidden) {
      this.root.open = false
      header.replaceChildren()
      list.replaceChildren()
      return
    }
    const current =
      items.find(item => item.status === "in_progress") ?? items.find(item => item.status !== "completed")
    const label = !current
      ? tr("全部完成")
      : this.running && current.status === "in_progress"
        ? tr("正在：{0}", maskSecrets(current.content))
        : tr("下一步：{0}", maskSecrets(current.content))
    const done = items.filter(item => item.status === "completed").length
    const bar = el("progress")
    bar.max = items.length
    bar.value = done
    bar.setAttribute("aria-label", tr("待办事项"))
    header.replaceChildren(
      icon(ListChecks),
      el("strong", "", done + "/" + items.length),
      el("span", "truncate", label),
      bar,
      icon(ChevronDown, 16),
    )
    list.replaceChildren(
      ...items.map(item => {
        const done = item.status === "completed"
        const active = item.status === "in_progress" && this.running
        const row = el("li", done ? "done" : active ? "active" : "")
        const text = maskSecrets(item.content)
        const status = done ? tr("已完成") : active ? tr("进行中") : tr("待开始")
        row.setAttribute("aria-label", status + " · " + text)
        if (item === current) row.setAttribute("aria-current", "step")
        row.append(icon(done ? CheckCircle2 : active ? CircleDot : Circle, 15), el("span", "", text))
        return row
      }),
    )
  }
}
