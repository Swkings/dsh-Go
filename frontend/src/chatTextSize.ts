import { ALargeSmall } from "lucide"
import { tr } from "./i18n"
import { button, el, modal, notify } from "./ui"

const preference = "dsh-go.chat-text-scale"
const base = 16
const scaleProperty = "--chat-text-scale"

function parseSize(text: string, unit = 1) {
  if (!/^\d+(?:\.\d+)?$/.test(text)) return
  const size = Number(text) * unit
  return size >= 8 && size <= 32 ? size : undefined
}

function readSize() {
  return parseSize(localStorage.getItem(preference) ?? "", base) ?? base
}

function saveScale(scale: string) {
  try {
    localStorage.setItem(preference, scale)
    return localStorage.getItem(preference) === scale
  } catch {
    return false
  }
}

export function restoreChatTextSize() {
  document.documentElement.style.setProperty(scaleProperty, String(readSize() / base))
}

export function chatTextSizeButton() {
  const entry = button(tr("对话字号"), ALargeSmall)
  entry.append(el("small", "muted", String(readSize())))
  return entry
}

function keepPlace(log: HTMLElement) {
  if (log.scrollHeight - log.clientHeight - log.scrollTop < 50) {
    return () => {
      log.scrollTop = log.scrollHeight
    }
  }
  const top = log.getBoundingClientRect().top
  for (const row of log.querySelectorAll(".message, .agent-message, .replay-row")) {
    const rect = row.getBoundingClientRect()
    if (rect.bottom <= top) continue
    return () => {
      log.scrollTop += row.getBoundingClientRect().top - rect.top
    }
  }
}

export function showChatTextSize() {
  const dialog = modal(tr("对话字号"))
  dialog.className = "chat-size-dialog"
  const hint = el("div", "muted", tr("请输入 8 至 32 之间的数值，如 16.5。"))
  hint.id = "chat-size-range"
  const input = el("input")
  input.inputMode = "decimal"
  input.autocomplete = "off"
  input.autofocus = true
  input.setAttribute("aria-label", tr("对话字号"))
  input.setAttribute("aria-describedby", hint.id)
  const reset = button(tr("恢复默认"))
  const fields = el("div", "chat-size-fields")
  fields.append(input, reset)
  const preview = el("div", "chat-size-preview", tr("想从哪里开始？"))
  const error = el("div", "problem")
  error.setAttribute("role", "alert")
  const actions = el("div", "actions")
  const cancel = button(tr("取消"))
  const save = button(tr("保存"), undefined, "primary")
  actions.append(cancel, save)

  function update() {
    const size = parseSize(input.value.trim())
    save.disabled = size === undefined
    hint.className = save.disabled ? "problem" : "muted"
    input.setAttribute("aria-invalid", String(save.disabled))
    error.textContent = ""
    preview.style.setProperty(scaleProperty, size === undefined ? "" : String(size / base))
  }
  function select(size: number) {
    input.value = String(size)
    update()
    input.focus()
    input.select()
  }
  input.oninput = update
  input.onkeydown = event => {
    if (event.key === "Enter" && !event.isComposing) save.click()
  }
  reset.onclick = () => select(base)
  cancel.onclick = () => dialog.close()
  save.onclick = () => {
    const size = parseSize(input.value.trim())
    if (size === undefined) return
    const scale = String(size / base)
    if (!saveScale(scale)) {
      error.textContent = tr("无法确认字号已保存，请重试。")
      return
    }
    const logs = document.querySelectorAll<HTMLElement>(".chat-scroll, .agent-log, .replay-body")
    const positions = [...logs].filter(log => log.clientHeight).map(keepPlace)
    document.documentElement.style.setProperty(scaleProperty, scale)
    for (const restore of positions) restore?.()
    dialog.close()
    notify(tr("对话字号已设为 {0}。", size))
  }
  dialog.append(
    hint,
    fields,
    error,
    actions,
    el("strong", "", tr("预览")),
    preview,
    el("small", "muted", tr("适用于此设备上的对话、Agent 和回放。")),
  )
  dialog.showModal()
  select(readSize())
  return dialog
}
