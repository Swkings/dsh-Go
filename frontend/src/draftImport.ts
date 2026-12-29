import { api } from "./api"
import { tr } from "./i18n"
import { preferenceFailure, preferencePicker } from "./sessionFolderImport"
import { button, el } from "./ui"

export function showDraftImport(
  scope: string,
  id: string,
  restore: (text: string, dialog: HTMLDialogElement) => Promise<string>,
) {
  const { dialog, status, summary, actions, choose } = preferencePicker(
    tr("恢复旧版文字草稿"),
    "draft-import-preview",
    tr("选择旧版偏好文件（JSON 或 XML）。草稿没有主机标识，请核对来源。确认后只填入空白输入框，不会发送。"),
  )
  summary.setAttribute("role", "status")
  choose.onclick = async () => {
    choose.disabled = true
    summary.replaceChildren()
    status.textContent = ""
    actions.replaceChildren(choose)
    try {
      const text = await api.previewLegacyDraft(scope, id)
      if (!dialog.open || !text) return
      const preview = el("textarea")
      preview.readOnly = true
      preview.rows = 6
      preview.setAttribute("aria-label", tr("恢复旧版文字草稿"))
      preview.value = text
      summary.append(el("p", "", id ? tr("当前对话") : tr("新对话")), preview)
      const confirm = button(tr("填入输入框"), undefined, "primary")
      actions.append(confirm)
      confirm.onclick = async () => {
        if (!dialog.open || !actions.contains(confirm)) return
        choose.disabled = confirm.disabled = true
        const error = await restore(text, dialog)
        if (!dialog.open) return
        if (!error) return dialog.close()
        status.textContent = error
        choose.disabled = confirm.disabled = false
      }
    } catch (error) {
      if (dialog.open) status.textContent = preferenceFailure(error)
    } finally {
      choose.disabled = false
    }
  }
  dialog.showModal()
  return dialog
}
