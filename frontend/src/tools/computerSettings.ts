import { api } from "../api"
import { tr } from "../i18n"
import { el, modal } from "../ui"
import { action, field, row } from "./common"

export function editComputer(key: string, refresh: () => Promise<void>, problem: (e: unknown) => string) {
  const dialog = modal(tr("编辑已保存的电脑"))
  const error = el("p", "problem")
  error.setAttribute("role", "alert")
  const box = el("div", "tool-list")
  const token = field(tr("中继访问令牌（可选）"), "password")
  dialog.append(box, error)
  dialog.addEventListener("close", () => {
    token.value = ""
  })
  dialog.showModal()
  void load()

  async function load() {
    try {
      const saved = await api.readComputerSettings(key)
      if (!dialog.open) return
      const name = field(tr("显示名称"), "text", saved.name)
      const relay = field(tr("中继服务地址"), "url", saved.relay)
      const clear = field(tr("清除令牌"), "checkbox")
      const clearRow = el("label", "tool-row")
      clearRow.append(clear, tr("清除令牌"))
      function addressChanged() {
        token.value = ""
        clear.checked = false
        const same = saved.hasToken && relay.value.trim() === saved.relay
        clearRow.hidden = !same
        token.disabled = !relay.value.trim()
        token.placeholder = same ? tr("留空保留现有令牌") : tr("中继访问令牌（可选）")
      }
      relay.oninput = addressChanged
      clear.onchange = () => {
        token.value = ""
        token.disabled = clear.checked
      }
      addressChanged()

      const save = action(
        tr("保存"),
        async () => {
          if (!dialog.open) return
          const secret = token.value.trim()
          token.value = error.textContent = ""
          box.inert = true
          try {
            await api.saveComputerSettings(
              key,
              saved.revision,
              name.value.trim(),
              relay.value.trim(),
              secret,
              clear.checked,
            )
            if (!dialog.open) return
            dialog.close()
            await refresh()
          } catch (e) {
            error.textContent = problem(e)
          } finally {
            box.inert = false
          }
        },
        "primary",
      )
      box.append(
        el("span", "muted", tr("显示名称")),
        name,
        el("span", "muted", tr("自建中继")),
        relay,
        token,
        clearRow,
        el("p", "muted", tr("中继设置在下次连接时生效。更换或清空地址会移除旧令牌。")),
        row(
          action(tr("取消"), () => dialog.close()),
          save,
        ),
      )
      name.focus()
    } catch (e) {
      error.textContent = problem(e)
    }
  }
  return dialog
}
