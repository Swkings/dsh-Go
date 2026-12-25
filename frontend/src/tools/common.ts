import { tr } from "../i18n"
import { api } from "../api"
import { button, el, errorText, modal, notify } from "../ui"

export function row(...items: HTMLElement[]) {
  const div = el("div", "tool-row")
  div.append(...items)
  return div
}

export function card(title: string, subtitle = "") {
  const section = el("section", "tool-card")
  section.append(el("h3", "", title))
  if (subtitle) section.append(el("p", "muted", subtitle))
  return section
}

export function action(label: string, run: () => unknown, style = "") {
  const b = button(label, undefined, style)
  b.onclick = async () => {
    b.disabled = true
    try {
      await run()
    } catch (e) {
      notify(errorText(e))
    } finally {
      b.disabled = false
    }
  }
  return b
}

export function field(label: string, type = "text", value = "") {
  const input = el("input")
  input.type = type
  input.value = value
  input.autocomplete = "off"
  input.spellcheck = false
  input.placeholder = label
  input.setAttribute("aria-label", label)
  return input
}

export function confirmAction(title: string, detail: string, run: () => Promise<unknown>) {
  const d = modal(title)
  const error = el("p", "problem")
  const confirm = action(
    tr("确定"),
    async () => {
      try {
        await run()
        d.close()
      } catch (e) {
        error.textContent = errorText(e)
      }
    },
    "danger",
  )
  d.append(
    el("p", "", detail),
    error,
    row(
      action(tr("取消"), () => d.close()),
      confirm,
    ),
  )
  d.showModal()
  return d
}

export function rename(title: string, value: string, save: (text: string) => Promise<void>) {
  const dialog = modal(title)
  const input = field(tr("名称"), "text", value)
  const error = el("p", "problem")
  const submit = action(
    tr("保存"),
    async () => {
      if (!input.value.trim()) return
      try {
        await save(input.value.trim())
        dialog.close()
      } catch (e) {
        error.textContent = errorText(e)
      }
    },
    "primary",
  )
  input.onkeydown = event => {
    if (event.key === "Enter" && !event.isComposing) submit.click()
  }
  dialog.append(input, error, row(submit))
  dialog.showModal()
  input.select()
}

export async function sessionSelect(change: (id: string) => void, current?: string) {
  const select = el("select")
  select.setAttribute("aria-label", tr("选择会话"))
  select.add(new Option(tr("选择会话"), ""))
  for (const s of await api.sessions()) {
    select.add(new Option(s.title || s.cwd || s.sessionId, s.sessionId))
  }
  if (select.length === 1) select.options[0].text = tr("请先创建会话")
  select.onchange = () => change(select.value)
  if (current) {
    select.value = current
    if (select.value) change(current)
  }
  return select
}
