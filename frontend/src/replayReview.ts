import type { Message } from "./api"
import type { Draft, Entry } from "../bindings/github.com/Swkings/dsh-Go/internal/share/models"
import { tr } from "./i18n"
import { button, el, errorText } from "./ui"
import { messageText, redact } from "./exportContent"

export function replayError(error: unknown) {
  const code = errorText(error)
  if (error instanceof Error && error.message.startsWith("ohos/")) return code
  if (code.includes("share/too-large")) return tr("文件或消息超过回放格式的大小限制。")
  if (code.includes("share/kind")) return tr("此文件不是对话回放。请在对应的导入页面打开。")
  if (code.includes("share/newer")) return tr("请更新应用后再打开此回放。")
  if (code.includes("share/dialog")) return tr("无法打开文件选择器。")
  if (code.includes("share/write")) return tr("保存回放失败。")
  if (code.includes("share/review")) return tr("请核对标题和消息内容。")
  return tr("无法读取此对话回放文件。")
}

export function elapsed(ms: number) {
  const seconds = Math.floor(ms / 1000)
  return Math.floor(seconds / 60) + ":" + String(seconds % 60).padStart(2, "0")
}

function reviewedEntries(messages: Message[], start: number, thinking: boolean, tools: boolean) {
  const entries: Entry[] = []
  const calls = new Map<string, string>()
  let t = 0
  for (const message of messages) {
    if (message.time) t = Math.max(t, message.time - start)
    const text = messageText(message)
    if (message.role === "tool") {
      if (!tools) continue
      if (message.toolStart) {
        if (message.toolCallId) calls.set(message.toolCallId, text)
        continue
      }
      const name = calls.get(message.toolCallId ?? "") || tr("工具")
      entries.push({ type: "tool", t, name, result: text, status: message.toolFailed ? "failed" : "ok" })
    } else if (message.role === "assistant") {
      const think = thinking && message.reasoning ? redact(message.reasoning) : undefined
      if (text || think) entries.push({ type: "reply", t, text, think })
    } else if (text) entries.push({ type: message.role === "user" ? "user" : "notice", t, text })
  }
  return entries
}

// Only fields visible to the reviewer are serialized. DOM edits never have to
// be parsed back into roles or split on delimiters supplied by the Host.
export function replayReview(title: string, messages: Message[], thinking: boolean, tools: boolean) {
  const timestamp = messages.find(m => m.time)?.time
  const start = timestamp ?? Date.now()
  const draft: Draft = {
    title: redact(title),
    start: new Date(start).toISOString(),
    thinking,
    tools,
    entries: reviewedEntries(messages, start, thinking, tools),
  }
  const root = el("section", "replay-review")
  const titleField = el("input")
  titleField.value = draft.title
  titleField.setAttribute("aria-label", tr("对话标题"))
  root.append(titleField, el("small", "muted", draft.start))
  if (!timestamp) root.append(el("p", "muted", tr("消息时间缺失，使用导出时间。")))
  function editable(parent: HTMLElement, label: string, value: string, write: (value: string) => void) {
    const field = el("textarea")
    field.rows = Math.min(12, Math.max(2, value.split("\n").length))
    field.spellcheck = false
    field.setAttribute("aria-label", label)
    field.value = value
    field.oninput = () => write(field.value)
    parent.append(el("small", "muted", label), field)
  }
  for (const entry of draft.entries ?? []) {
    const row = el("article")
    const head = el("header")
    const role =
      entry.type === "user"
        ? tr("我")
        : entry.type === "reply"
          ? "DSH"
          : entry.type === "tool"
            ? tr("工具")
            : tr("系统")
    const remove = button(tr("移除"))
    remove.onclick = () => {
      draft.entries = draft.entries!.filter(item => item !== entry)
      row.remove()
      root.dispatchEvent(new Event("input", { bubbles: true }))
    }
    head.append(el("strong", "", role), el("small", "muted", elapsed(entry.t)), remove)
    row.append(head)
    if (entry.type === "tool") {
      head.insertBefore(el("small", "", entry.status === "ok" ? tr("已完成") : tr("失败")), remove)
      editable(row, tr("工具"), entry.name!, v => (entry.name = v))
      editable(row, tr("工具输出"), entry.result!, v => (entry.result = v))
    } else {
      if (entry.think) editable(row, tr("思考过程"), entry.think, v => (entry.think = v))
      editable(row, tr("消息"), entry.text!, v => (entry.text = v))
    }
    root.append(row)
  }
  return {
    root,
    valid: () => !!titleField.value.trim() && !!draft.entries?.length,
    review() {
      let changed = false
      for (const field of root.querySelectorAll<HTMLInputElement | HTMLTextAreaElement>("input,textarea")) {
        const safe = redact(field.value)
        if (safe !== field.value) {
          changed = true
          field.value = safe
          field.dispatchEvent(new Event("input", { bubbles: true }))
        }
      }
      draft.title = titleField.value
      return changed ? undefined : draft
    },
  }
}
