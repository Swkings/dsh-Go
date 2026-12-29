import { Blocks } from "lucide"
import { tr } from "./i18n"
import { action, field, row } from "./tools/common"
import { mountNativePanels } from "./tools/nativePanels"
import { el, iconButton, modal, setIconTitle } from "./ui"

export class SessionPanels {
  readonly button = iconButton(tr("当前对话的插件面板"), Blocks)
  private scope = ""
  private hidden = false
  private dismiss?: () => void

  constructor() {
    this.button.classList.add("session-panels-button")
    this.button.hidden = true
  }

  relabel() {
    this.close()
    setIconTitle(this.button, tr("当前对话的插件面板"))
  }

  close() {
    const dismiss = this.dismiss
    this.dismiss = undefined
    dismiss?.()
  }

  setHidden(hidden: boolean) {
    this.hidden = hidden
    this.button.hidden = hidden || !this.scope
  }

  bind(id: string, scope: string) {
    if (scope === this.scope) return
    this.close()
    this.scope = scope
    this.button.hidden = this.hidden || !scope
    this.button.onclick = scope ? () => this.open(id, scope) : null
  }

  private open(id: string, scope: string) {
    if (this.hidden || this.dismiss || scope !== this.scope) return
    const dialog = modal(tr("当前对话的插件面板"))
    dialog.classList.add("native-panel")
    const search = field(tr("搜索名称"))
    const list = el("div", "tool-list")
    const panels = mountNativePanels(list, search, { id, scope })
    dialog.append(
      row(search, action(tr("刷新"), panels.refresh)),
      el("p", "", tr("打开面板时，主机会向该插件提供当前对话 ID。这里只显示只读快照。")),
      list,
    )
    search.oninput = panels.filter
    const dismiss = () => {
      panels.close()
      if (dialog.open) dialog.close()
    }
    this.dismiss = dismiss
    dialog.addEventListener("close", () => {
      if (this.dismiss === dismiss) this.close()
    })
    dialog.showModal()
  }
}
