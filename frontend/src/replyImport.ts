import { api } from "./api"
import { tr } from "./i18n"
import { showPreferenceImport } from "./preferenceImport"

export function showReplyImport(scope: string) {
  return showPreferenceImport({
    title: tr("导入旧版回答版本"),
    name: "reply-import-preview",
    hint: tr(
      "选择旧版偏好文件（JSON 或 XML）。将读取当前主机的会话历史以核对版本关系，只在本机保存关系，不修改消息。请确认文件来自同一台设备。",
    ),
    success: tr("已导入并核对回答版本。"),
    preview: () => api.previewLegacyReplyVersions(scope),
    summary: preview => tr("已核实 {0} 条版本关系，跳过 {1} 条。", preview.forks, preview.skipped),
    apply: id => api.applyLegacyReplyVersions(scope, id),
  })
}
