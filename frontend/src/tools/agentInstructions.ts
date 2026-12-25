import { tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { button, el, notify } from "../ui"
import type { AgentTarget } from "./agentTarget"
import { action, row } from "./common"

type FileEntry = { path: string; scope: string; exists: boolean }

function scope(file: FileEntry) {
  switch (file.scope) {
    case "project":
      return tr("项目级")
    case "user":
      return tr("用户级")
    case "local":
      return tr("本地级")
    default:
      return file.scope
  }
}

export async function instructionFiles(
  dialog: (title: string) => HTMLDialogElement,
  agent: AgentTarget["agent"],
  key: string,
  issue: (error: unknown) => string,
) {
  const inventory = dialog(tr("指令文件"))
  const list = el("div", "tool-list agent-saved")
  inventory.append(list)
  inventory.showModal()

  async function load() {
    list.replaceChildren(el("p", "muted", tr("正在读取…")))
    try {
      const result = await agent<{ instructionFiles: FileEntry[] }>("inventory", { key })
      if (!inventory.open) return
      list.replaceChildren()
      for (const file of result.instructionFiles) {
        if (!file.path || typeof file.path !== "string" || typeof file.exists !== "boolean") continue
        const name = file.path.split(/[\\/]/).pop() || file.path
        const entry = action(name, () => edit(file, name))
        const label = [scope(file), file.exists ? "" : tr("保存时创建"), file.path].filter(Boolean)
        entry.append(el("small", "muted", label.join(" · ")))
        list.append(entry)
      }
      if (!list.childElementCount) list.append(el("p", "muted", tr("此会话未列出指令文件。")))
    } catch (error) {
      list.replaceChildren(el("p", "problem", issue(error)))
    }
    if (inventory.open) list.append(action(tr("刷新"), load))
  }

  async function edit(file: FileEntry, name: string) {
    const d = dialog(name)
    const path = file.path
    const status = el("p", "muted", file.exists ? tr("正在读取文件…") : tr("保存时创建"))
    const context = [scope(file), path].filter(Boolean).join(" · ")
    const privateFile = tr("文件可能含有凭据，请在主机上编辑。")
    d.append(el("code", "", context), status)
    d.showModal()
    let original = ""
    if (file.exists) {
      try {
        const result = await agent("instruction-file", { key, path })
        if (!d.open) return
        original = result.text
        // A masked editor would silently overwrite the original values.
        if (maskSecrets(original) !== original) {
          status.className = "problem"
          status.textContent = privateFile
          return
        }
        status.textContent = ""
      } catch (error) {
        status.className = "problem"
        status.textContent = issue(error)
        return
      }
    }
    const text = el("textarea")
    text.spellcheck = false
    text.setAttribute("aria-label", name)
    text.value = original
    // A textarea normalizes CRLF on assignment. Opening a Windows file must
    // not mark it as dirty, and an edit keeps its line-ending convention.
    const clean = text.value
    function contents() {
      if (text.value === clean) return original
      return original.includes("\r\n") && !/[\r\n]/.test(original.replaceAll("\r\n", ""))
        ? text.value.replaceAll("\n", "\r\n")
        : text.value
    }
    const close = d.querySelector("header button") as HTMLButtonElement
    const save = button(tr("保存"), undefined, "primary")
    const buttons = row(save)
    const prompt = el("strong")
    const warning = el("p", "problem")
    warning.setAttribute("role", "alert")
    const cancel = action(tr("取消"), () => {
      prompt.textContent = ""
      text.readOnly = false
      buttons.replaceChildren(save)
      text.focus()
    })
    function dismiss() {
      if (close.disabled) return
      if (text.value === clean) {
        d.close()
        return
      }
      text.readOnly = true
      prompt.textContent = tr("放弃未保存的修改？")
      buttons.replaceChildren(
        cancel,
        action(tr("放弃修改"), () => d.close(), "danger"),
      )
    }
    close.onclick = dismiss
    d.oncancel = event => {
      event.preventDefault()
      dismiss()
    }
    save.onclick = () => {
      if (maskSecrets(text.value) !== text.value) {
        warning.textContent = privateFile
        return
      }
      warning.textContent = ""
      text.readOnly = true
      prompt.textContent = file.exists ? tr("覆盖此指令文件？") : tr("创建此指令文件？")
      buttons.replaceChildren(cancel, action(tr("确定"), write, "primary"))
    }
    async function write() {
      if (!d.open || close.disabled) return
      close.disabled = cancel.disabled = true
      warning.textContent = ""
      try {
        // Go reads the exact path back on the same connection before success.
        await agent("instruction-file-save", { key, path, text: contents() })
        if (!d.open) return
        d.close()
        notify(tr("文件已保存"))
        if (inventory.open) await load()
      } catch (error) {
        const code = issue(error)
        const unknown = /instruction-(save-unknown|readback-failed)|gateway\/pair-changed/.test(code)
        warning.textContent = unknown ? tr("无法确认文件内容，请重新打开核对，勿重复保存。") : code
        save.disabled = unknown
        if (unknown && inventory.open) void load()
        text.readOnly = false
        prompt.textContent = ""
        buttons.replaceChildren(save)
      } finally {
        close.disabled = cancel.disabled = false
      }
    }
    d.append(text, prompt, warning, buttons)
    text.focus()
  }
  await load()
}
