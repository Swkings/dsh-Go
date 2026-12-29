import { api } from "../api"
import { tr } from "../i18n"
import { showPreferenceImport } from "../preferenceImport"
import type { WorkspacePicker } from "../workspacePicker"

export function showWorkspaceImport(picker: WorkspacePicker, signal: AbortSignal) {
  const scope = picker.importScope
  const dialog = showPreferenceImport({
    title: tr("导入旧版置顶与分组"),
    name: "workspace-import-preview",
    hint: tr(
      "请选取旧版偏好文件（JSON 或 XML）。只导入当前主机上可核实的工作区置顶和分组，保留当前选择与最近目录。本机记录不含设备标识，请核对文件来源。",
    ),
    success: tr("已导入并核对工作区置顶与分组。"),
    preview: async owner => {
      await picker.flush()
      if (!owner.open) return null
      if (scope !== picker.importScope) throw new Error("drawer/expired")
      const preview = await api.previewLegacyWorkspaceOrganization(scope)
      if (scope !== picker.importScope) throw new Error("drawer/expired")
      return preview
    },
    summary: preview => tr("置顶 {0} 项，分组 {1} 项，跳过 {2} 项。", preview.pinned, preview.grouped, preview.skipped),
    apply: id => picker.applyImport(scope, id),
  })
  const dismiss = () => dialog.close()
  signal.addEventListener("abort", dismiss)
  dialog.addEventListener("close", () => signal.removeEventListener("abort", dismiss))
}
