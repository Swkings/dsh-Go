import { Search, X } from "lucide"
import { tr } from "./i18n"
import { button, el, iconButton, modal, setIconTitle } from "./ui"
import type { WorkspacePicker } from "./workspacePicker"
import { workspaceLabel, workspaceSections } from "./workspaceOrganization"

export class WorkspaceSearch {
  readonly button = iconButton("", Search)
  private dialog?: HTMLDialogElement
  private render?: () => void

  constructor(private source: WorkspacePicker) {
    this.button.onclick = () => this.open()
  }

  update() {
    setIconTitle(this.button, tr("搜索工作区"))
    this.button.hidden = (this.source.spaces?.size ?? 0) < 5
    if (!this.source.spaces) this.dialog?.close()
    else this.render?.()
  }

  private open() {
    const d = modal(tr("搜索工作区"))
    this.dialog = d
    const row = el("div", "tool-row workspace-search")
    const query = el("input")
    query.type = "search"
    query.placeholder = tr("名称、路径或分组")
    query.setAttribute("aria-label", query.placeholder)
    const clear = iconButton(tr("清除搜索"), X)
    row.append(query, clear)
    const results = el("div", "tool-list workspace-results")
    d.append(row, results)
    const add = (label: string, id: string) => {
      const pick = button(label)
      pick.setAttribute("aria-pressed", String(this.source.root.value === id))
      pick.onclick = () => {
        if (!d.open || (id && !this.source.spaces?.has(id))) return
        this.source.root.value = id
        this.source.root.dispatchEvent(new Event("change"))
        d.close()
      }
      results.append(pick)
    }
    const render = () => {
      const spaces = this.source.spaces
      if (!spaces) return
      clear.hidden = !query.value
      results.replaceChildren()
      if (!query.value.trim()) add(tr("全部对话"), "")
      for (const { title, items } of workspaceSections(
        spaces,
        this.source.layout,
        query.value,
        this.source.localMobile,
      )) {
        if (title) results.append(el("strong", "", title))
        for (const w of items) add(workspaceLabel(w, this.source.localMobile), w.workspaceId)
      }
      if (!results.childElementCount) results.append(el("p", "muted", tr("没有匹配的工作区")))
    }
    this.render = query.oninput = render
    clear.onclick = () => {
      query.value = ""
      render()
      query.focus()
    }
    d.addEventListener("close", () => {
      if (this.dialog === d) this.dialog = this.render = undefined
    })
    render()
    d.showModal()
    query.focus()
  }
}
