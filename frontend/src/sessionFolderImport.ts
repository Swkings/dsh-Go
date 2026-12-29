import { tr, translatedLabels } from "./i18n"
import type { SessionFolders } from "./sessionFolders"
import { button, el, modal, notify } from "./ui"

const messages = translatedLabels({
  "draft-import/missing": "偏好文件中没有可用于当前对话的文字草稿。",
  "draft-import/sensitive": "草稿可能含有凭据或私密链接，已停止导入。",
  "reply-import/invalid-file": "文件无效或没有当前主机的回答版本记录。",
  "reply-import/check-failed": "无法核对主机上的版本关系，未导入。",
  "reply-import/not-empty": "已有回答版本记录，无法导入。",
  "reply-import/unconfirmed": "无法确认导入结果，请重新连接后查看回答版本。",
  "workspace-import/invalid-file": "文件无效或没有当前主机的工作区设置。",
  "workspace-import/check-failed": "无法核对主机的工作区列表，未导入。",
  "workspace-import/not-empty": "已有工作区置顶或分组，无法导入。",
  "workspace-import/unconfirmed": "无法确认导入结果，请重新连接后查看工作区。",
  "unread-import/invalid-file": "文件无效或没有当前主机的阅读记录。",
  "unread-import/unconfirmed": "无法确认恢复结果，请重新连接后查看未读对话。",
  "drawer/invalid-file": "文件无效或没有当前主机的会话文件夹设置。",
  "drawer/not-empty": "已有会话文件夹，无法导入。",
  "drawer/expired": "预览已失效，请重新选择偏好文件。",
  "drawer/list-failed": "无法核对主机会话列表，未导入。",
  "drawer/unconfirmed": "暂时无法核对导入结果，请刷新会话列表。",
  "share/dialog": "无法打开文件选择器。",
  "share/read": "无法读取所选文件，请检查文件是否仍可访问。",
  "preferences/import-cleanup": "无法清理偏好文件的临时副本，已停止导入。",
})

export function preferenceFailure(error: unknown) {
  const text = error instanceof Error ? error.message : String(error)
  const code = Object.keys(messages).find(key => text.includes(key))
  return code ? messages[code] : tr("无法导入，请检查主机连接和本机安全存储。")
}

export function preferencePicker(title: string, name: string, hint: string) {
  const dialog = modal(title)
  dialog.classList.add("folder-selection", name)
  const close = dialog.querySelector("header button") as HTMLButtonElement
  dialog.oncancel = event => {
    if (close.disabled) event.preventDefault()
  }
  const status = el("p", "problem")
  status.setAttribute("role", "alert")
  const summary = el("div")
  const actions = el("div", "actions")
  const choose = button(tr("选择偏好文件"))
  actions.append(choose)
  dialog.append(el("p", "muted", hint), summary, status, actions)
  return { dialog, close, status, summary, actions, choose }
}

export function showFolderImport(state: SessionFolders) {
  const { dialog, close, status, summary, actions, choose } = preferencePicker(
    tr("导入旧版会话文件夹"),
    "folder-import-preview",
    tr(
      "请选择旧版偏好设置的 JSON 或 XML。只导入当前主机的文件夹和可核实的会话归属，不导入登录信息。本机记录不含硬件标识，请确认文件来自这台设备。",
    ),
  )
  choose.onclick = async () => {
    choose.disabled = true
    summary.replaceChildren()
    status.textContent = ""
    actions.replaceChildren(choose)
    try {
      await state.flush()
      if (!dialog.open) return
      const preview = await state.previewImport()
      if (!dialog.open || !preview) return
      summary.append(
        el(
          "p",
          "",
          tr(
            "{0} 个文件夹，已核实 {1} 个会话，跳过 {2} 个会话。",
            preview.folders,
            preview.sessions,
            preview.skipped,
          ),
        ),
      )
      if (preview.masked)
        summary.append(el("p", "", tr("已遮挡 {0} 个可能含敏感信息的名称。", preview.masked)))
      const sort = el("input")
      sort.type = "checkbox"
      const created = preview.sort === "created"
      const confirm = button(tr("确认导入"), undefined, "primary")
      if (created !== state.created) {
        const label = el("label")
        label.append(sort, tr("同时采用旧版排序「{0}」", created ? tr("创建时间") : tr("最近活动")))
        summary.append(label)
        sort.onchange = () => {
          confirm.disabled = !preview.folders && !sort.checked
        }
      } else if (!preview.folders) return
      confirm.disabled = !preview.folders
      actions.append(confirm)
      confirm.onclick = async () => {
        if (!dialog.open || !actions.contains(confirm)) return
        confirm.disabled = choose.disabled = close.disabled = sort.disabled = true
        try {
          await state.applyImport(preview, sort.checked)
          if (!dialog.open) return
          dialog.close()
          notify(tr("已核对导入的会话文件夹。"))
        } catch (error) {
          if (!dialog.open) return
          summary.replaceChildren()
          confirm.remove()
          status.textContent = state.problem || preferenceFailure(error)
          choose.disabled = !state.canImport
        } finally {
          close.disabled = false
        }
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
