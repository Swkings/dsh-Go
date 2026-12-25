import { ArrowDown, ArrowUp, FolderOpen } from "lucide"
import * as service from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { ScriptEntry } from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { button, el, iconButton } from "../ui"
import { row } from "./common"
import { tavernError } from "./tavernError"
import "./tavernScripts.css"

function nameOf(entry: ScriptEntry) {
  return maskSecrets(entry.name).trim() || (entry.folder ? tr("未命名文件夹") : tr("未命名脚本"))
}

export function scriptLibrary(dialog: HTMLDialogElement) {
  const body = el("fieldset", "tavern-library")
  const status = el("p", "muted")
  status.setAttribute("role", "status")
  const path: string[] = []
  let library: ScriptEntry[] = []
  dialog.classList.add("tavern-scripts")
  dialog.append(el("p", "", tr("启用后，脚本会出现在各对话的脚本列表中。导入或启用不会运行脚本。")), status, body)
  dialog.showModal()

  async function refresh(change?: () => Promise<boolean | void>) {
    if (body.disabled || !dialog.open) return
    body.disabled = true
    status.textContent = tr("正在加载…")
    try {
      if (change && (await change()) === false) {
        status.textContent = ""
        return
      }
      if (!dialog.open) return
      library = (await service.TavernGlobalScripts()) ?? []
      if (dialog.open) draw()
    } catch (e) {
      // A write may have succeeded before the read failed. Offer only a fresh read.
      const retry = button(tr("刷新"))
      retry.onclick = () => refresh()
      status.textContent = ""
      body.replaceChildren(el("p", "problem", tavernError(e)), row(retry))
    } finally {
      body.disabled = false
    }
  }

  function exportButton(id: string) {
    const save = button(id ? tr("导出 JSON") : tr("导出全部"), undefined, id ? "" : "tavern-script-export-all")
    save.onclick = async () => {
      body.disabled = true
      status.textContent = ""
      try {
        if (await service.TavernExportGlobalScripts(id)) status.textContent = tr("脚本已导出。")
      } catch (e) {
        status.textContent = tavernError(e)
      } finally {
        body.disabled = false
      }
    }
    return save
  }

  function remove(entry: ScriptEntry) {
    const cancel = button(tr("取消"))
    const confirm = button(tr("确认删除"), undefined, "danger")
    cancel.onclick = draw
    confirm.onclick = () => refresh(() => service.TavernDeleteGlobalScript(entry.id))
    status.textContent = ""
    body.replaceChildren(
      el("strong", "", nameOf(entry)),
      el("p", "", tr("将永久删除此项。删除文件夹也会删除其中的全部脚本。")),
      row(cancel, confirm),
    )
    cancel.focus()
  }

  function draw() {
    body.replaceChildren()
    status.textContent = ""
    let items = library
    const names: string[] = []
    for (const id of path) {
      const folder = items.find(item => item.folder && item.id === id)
      if (!folder) break
      names.push(nameOf(folder))
      items = folder.children ?? []
    }
    path.length = names.length
    const parent = path.at(-1) ?? ""
    if (parent) {
      const back = button(tr("返回"))
      back.onclick = () => {
        path.pop()
        draw()
      }
      body.append(row(back, el("strong", "", names.join(" / "))))
    } else {
      const load = button(tr("导入脚本"), undefined, "primary tavern-script-import")
      load.onclick = () => refresh(() => service.TavernImportGlobalScripts())
      const actions = row(load)
      if (items.length) actions.append(exportButton(""))
      body.append(actions)
    }
    if (!items.length) body.append(el("p", "", tr("这里还没有脚本。")))
    for (const [index, entry] of items.entries()) {
      const card = el("article", "tavern-script-entry")
      const name = nameOf(entry)
      const title = entry.folder ? button(name, FolderOpen, "tavern-script-folder") : el("strong", "", name)
      if (entry.folder) {
        title.onclick = () => {
          path.push(entry.id)
          draw()
          dialog.scrollTop = 0
        }
      }
      const head = row(title, el("small", "", entry.enabled ? tr("已启用") : tr("已停用")))
      const toggle = button(entry.enabled ? tr("停用") : tr("启用"))
      toggle.onclick = () => refresh(() => service.TavernSetGlobalScriptEnabled(entry.id, !entry.enabled))
      const drop = button(tr("删除"), undefined, "danger")
      drop.onclick = () => remove(entry)
      if (items.length > 1) {
        for (const delta of [-1, 1]) {
          const move = delta < 0 ? iconButton(tr("上移"), ArrowUp) : iconButton(tr("下移"), ArrowDown)
          const next = index + delta
          move.disabled = next < 0 || next >= items.length
          move.onclick = () => {
            const ids = items.map(item => item.id)
            ids.splice(index, 1)
            ids.splice(next, 0, entry.id)
            return refresh(() => service.TavernSetGlobalScriptOrder(parent, ids))
          }
          head.append(move)
        }
      }
      card.append(head, row(toggle, exportButton(entry.id), drop))
      body.append(card)
    }
  }
  void refresh()
}
