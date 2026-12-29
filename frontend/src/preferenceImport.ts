import { tr } from "./i18n"
import { preferenceFailure, preferencePicker } from "./sessionFolderImport"
import { button, notify } from "./ui"

export function showPreferenceImport<T extends { previewId: string }>(options: {
  title: string
  name: string
  hint: string
  success: string
  preview: (dialog: HTMLDialogElement) => Promise<T | null>
  summary: (preview: T) => string
  apply: (id: string) => Promise<void>
}) {
  const { dialog, close, status, summary, actions, choose } = preferencePicker(options.title, options.name, options.hint)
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
      const preview = await options.preview(dialog)
      if (!dialog.open) return
      summary.textContent = preview ? options.summary(preview) : ""
      if (!preview?.previewId) return
      const confirm = button(tr("确认导入"), undefined, "primary")
      actions.append(confirm)
      confirm.onclick = async () => {
        if (!dialog.open || !actions.contains(confirm)) return
        confirm.disabled = choose.disabled = close.disabled = true
        summary.textContent = tr("正在执行操作…")
        try {
          await options.apply(preview.previewId)
          if (!dialog.open) return
          dialog.close()
          notify(options.success)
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
