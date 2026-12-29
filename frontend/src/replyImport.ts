import { api } from "./api"
import { tr } from "./i18n"
import { preferenceFailure, preferencePicker } from "./sessionFolderImport"
import { button, notify } from "./ui"

export function showReplyImport(scope: string) {
  const { dialog, close, status, summary, actions, choose } = preferencePicker(
    tr("导入旧版回答版本"),
    "reply-import-preview",
    tr(
      "选择旧版偏好文件（JSON 或 XML）。将读取当前主机的会话历史以核对版本关系，只在本机保存关系，不修改消息。请确认文件来自同一台设备。",
    ),
  )
  summary.setAttribute("role", "status")
  function failed(error: unknown) {
    actions.replaceChildren(choose)
    summary.textContent = ""
    status.textContent = preferenceFailure(error)
  }
  choose.onclick = async () => {
    choose.disabled = true
    actions.replaceChildren(choose)
    status.textContent = ""
    summary.textContent = tr("正在读取…")
    try {
      const preview = await api.previewLegacyReplyVersions(scope)
      if (!dialog.open) return
      summary.textContent = preview
        ? tr("已核实 {0} 条版本关系，跳过 {1} 条。", preview.forks, preview.skipped)
        : ""
      if (!preview?.forks) return
      const confirm = button(tr("确认导入"), undefined, "primary")
      actions.append(confirm)
      confirm.onclick = async () => {
        if (!dialog.open || !actions.contains(confirm)) return
        confirm.disabled = choose.disabled = close.disabled = true
        summary.textContent = tr("正在执行操作…")
        try {
          await api.applyLegacyReplyVersions(scope, preview.previewId)
          if (!dialog.open) return
          dialog.close()
          notify(tr("已导入并核对回答版本。"))
        } catch (error) {
          if (dialog.open) failed(error)
        } finally {
          choose.disabled = close.disabled = false
        }
      }
    } catch (error) {
      if (dialog.open) failed(error)
    } finally {
      choose.disabled = false
    }
  }
  dialog.showModal()
  return dialog
}
