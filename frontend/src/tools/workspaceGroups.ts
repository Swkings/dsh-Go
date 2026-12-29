import { locale, tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { button, el, modal } from "../ui"
import type { WorkspacePicker } from "../workspacePicker"
import { field, row } from "./common"

export function workspaceControls(picker: WorkspacePicker, id: string, signal: AbortSignal) {
  const { groups, pinned } = picker.layout
  const pin = button(pinned.includes(id) ? tr("取消置顶") : tr("置顶"))
  const name = groups.get(id)
  const group = button(name ? tr("分组 · {0}", name) : tr("分组"))
  pin.disabled = group.disabled = picker.loading
  pin.onclick = () => {
    if (!signal.aborted) picker.togglePin(id)
  }
  group.onclick = () => {
    if (signal.aborted || !picker.spaces?.has(id)) return
    const dialog = modal(tr("分组"))
    const list = el("div", "tool-list workspace-results")
    const choose = (value: string) => {
      if (!signal.aborted && dialog.open) picker.setGroup(id, value)
      dialog.close()
    }
    const option = (value: string) => {
      const b = button(value || tr("未分组"))
      b.setAttribute("aria-pressed", String((name ?? "") === value))
      b.onclick = () => choose(value)
      list.append(b)
    }
    option("")
    const names = new Set<string>()
    for (const key of picker.spaces.keys()) {
      const value = groups.get(key)
      if (value) names.add(value)
    }
    for (const value of names) option(value)

    const input = field(tr("分组名称"))
    const create = button(tr("新建分组"), undefined, "primary")
    const problem = el("p", "problem")
    const segmenter = typeof Intl.Segmenter === "function" ? new Intl.Segmenter(locale()) : null
    const validate = () => {
      const value = input.value.trim()
      const size = segmenter ? [...segmenter.segment(value)].length : [...value].length
      problem.textContent =
        size > 24 || maskSecrets(value) !== value ? tr("分组名最多 24 个字符，请勿填写凭据。") : ""
      create.disabled = !value || !!problem.textContent
    }
    input.oninput = validate
    input.onkeydown = e => {
      if (e.key === "Enter" && !e.isComposing) create.click()
    }
    create.onclick = () => choose(input.value)
    validate()
    list.append(row(input, create), problem)
    dialog.append(list)
    const close = () => dialog.close()
    signal.addEventListener("abort", close, { once: true })
    dialog.addEventListener("close", () => signal.removeEventListener("abort", close))
    dialog.showModal()
  }
  return [pin, group]
}
