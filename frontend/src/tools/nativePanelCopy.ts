import { InvokeNativePanelCopy } from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { NativePanel, NativePanelCopy } from "../../bindings/github.com/Swkings/dsh-Go/internal/dsh/models"
import { locale, tr, translatedLabels } from "../i18n"
import { button, el } from "../ui"
import { row } from "./common"

const errors = translatedLabels({
  "panels/copy-stale": "面板或数据已变更。请刷新后重新核对。",
  "panels/copy-unsupported": "插件未返回可安全预览的复制内容。",
  "panels/denied": "主机拒绝了此操作。",
  "panels/unavailable": "无法读取插件面板，请稍后刷新。",
  "plugins/busy": "正在更改其他插件，请稍后刷新。",
  "panels/copy-unverified": "主机未确认操作结果。请刷新核对，不要重复提交。",
})

function preview(section: HTMLElement, text: string) {
  const label = tr("复制预览")
  const field = el("textarea")
  field.readOnly = true
  field.value = text
  field.setAttribute("aria-label", label)
  const write = button(tr("复制"))
  const status = el("small", "muted")
  status.setAttribute("role", "status")
  write.onclick = async () => {
    if (!write.isConnected) return
    write.disabled = true
    try {
      await navigator.clipboard.writeText(text)
      status.textContent = tr("已复制")
    } catch {
      status.textContent = tr("无法访问剪贴板，请选中文本手动复制")
      field.select()
    } finally {
      write.disabled = false
    }
  }
  section.replaceChildren(el("strong", "", label), field, row(write, status))
}

// The host callback and the clipboard write require separate user gestures.
// Keep the original snapshot visible even if the callback loses its reply.
export function mountNativePanelCopy(
  body: HTMLElement,
  refresh: HTMLButtonElement,
  connection: string,
  panel: NativePanel,
  action: NativePanelCopy,
  disconnected: () => void,
) {
  const section = el("section", "native-panel-copy tool-list")
  const ask = button(tr("向插件请求复制内容"))
  const label = el("strong", "", action.label)
  section.append(row(label, ask))
  body.append(section)
  let pending: ReturnType<typeof InvokeNativePanelCopy> | undefined
  let closed = false

  ask.onclick = () => {
    if (closed || !ask.isConnected) return
    const cancel = button(tr("取消"))
    const confirm = button(tr("确认调用"), undefined, "danger")
    const target = el("code", "", panel.package + "@" + action.version + " · " + action.panelId + " / copy")
    section.replaceChildren(
      label,
      target,
      el("p", "", tr("确认后，主机会调用此插件。插件可能执行其他操作，请只在信任它时继续。返回的文本需另行确认复制。")),
      row(cancel, confirm),
    )
    cancel.focus()
    cancel.onclick = () => {
      if (closed || !cancel.isConnected) return
      section.replaceChildren(row(label, ask))
      ask.focus()
    }
    confirm.onclick = async () => {
      if (closed || !confirm.isConnected || refresh.disabled) return
      refresh.disabled = true
      section.replaceChildren(el("p", "muted", tr("正在处理…")))
      try {
        pending = InvokeNativePanelCopy(connection, locale(), panel.revision, action.ticket)
        const result = await pending
        if (!closed) preview(section, result.text)
      } catch (error) {
        if (closed) return
        const code = error instanceof Error ? error.message : String(error)
        if (code === "dsh/disconnected") {
          pending = undefined
          disconnected()
          return
        }
        section.replaceChildren(el("p", "problem", errors[code] ?? errors["panels/copy-unverified"]))
      } finally {
        pending = undefined
        refresh.disabled = false
      }
    }
  }
  return () => {
    closed = true
    if (pending) void pending.cancel()
  }
}
