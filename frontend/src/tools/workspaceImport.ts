import { api } from "../api"
import { tr } from "../i18n"
import { preferenceFailure, preferencePicker } from "../sessionFolderImport"
import { button, notify } from "../ui"
import type { WorkspacePicker } from "../workspacePicker"

export function showWorkspaceImport(picker: WorkspacePicker, signal: AbortSignal) {
  const scope = picker.importScope
  const { dialog, close, status, summary, actions, choose } = preferencePicker(
    tr("导入旧版置顶与分组"),
    "workspace-import-preview",
    tr(
      "请选取旧版偏好文件（JSON 或 XML）。只导入当前主机上可核实的工作区置顶和分组，保留当前选择与最近目录。本机记录不含设备标识，请核对文件来源。",
    ),
  )
  summary.setAttribute("role", "status")
  const dismiss = () => dialog.close()
  signal.addEventListener("abort", dismiss)
  dialog.addEventListener("close", () => signal.removeEventListener("abort", dismiss))
  function failed(error: unknown) {
    summary.textContent = ""
    actions.replaceChildren(choose)
    status.textContent = preferenceFailure(error)
  }
  choose.onclick = async () => {
    choose.disabled = true
    status.textContent = ""
    actions.replaceChildren(choose)
    summary.textContent = tr("正在读取…")
    try {
      await picker.flush()
      if (!dialog.open) return
      if (scope !== picker.importScope) throw new Error("drawer/expired")
      const preview = await api.previewLegacyWorkspaceOrganization(scope)
      if (!dialog.open) return
      if (scope !== picker.importScope) throw new Error("drawer/expired")
      summary.textContent = preview
        ? tr("置顶 {0} 项，分组 {1} 项，跳过 {2} 项。", preview.pinned, preview.grouped, preview.skipped)
        : ""
      if (!preview?.previewId) return
      const confirm = button(tr("确认导入"), undefined, "primary")
      actions.append(confirm)
      confirm.onclick = async () => {
        if (!dialog.open || !actions.contains(confirm)) return
        confirm.disabled = choose.disabled = close.disabled = true
        summary.textContent = tr("正在执行操作…")
        try {
          await picker.applyImport(scope, preview.previewId)
          if (!dialog.open) return
          dialog.close()
          notify(tr("已导入并核对工作区置顶与分组。"))
        } catch (error) {
          if (dialog.open) failed(error)
        } finally {
          close.disabled = choose.disabled = false
        }
      }
    } catch (error) {
      if (dialog.open) failed(error)
    } finally {
      choose.disabled = false
    }
  }
  dialog.showModal()
}
