import { tr } from "../i18n"
import { el } from "../ui"

function count(value: unknown) {
  return typeof value === "number" && Number.isSafeInteger(value) && value >= 0
}

export function showSecrets(panel: HTMLElement, view?: Record<string, unknown> | null) {
  panel.replaceChildren()
  if (!view || (view.declared !== true && view.history !== true)) return
  panel.append(el("strong", "", tr("秘密槽")))
  if (view.declared === true) {
    const label =
      view.valid === true && count(view.slots) ? tr("当前声明 · {0} 个槽位", view.slots) : tr("无法核实当前声明")
    panel.append(el("p", "", label))
  }
  if (view.history === true) {
    const label =
      view.historyValid === true && count(view.bindings)
        ? tr("当前分支 · {0} 条历史绑定", view.bindings)
        : tr("无法核实当前分支的历史绑定")
    panel.append(el("p", "", label))
  }
  panel.append(el("p", "muted", tr("这里只显示数量。历史绑定不会授权解锁或发送秘密。")))
}
