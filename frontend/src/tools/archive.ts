import { tr } from "../i18n"
import { ExportSession } from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { el, errorText, modal, notify } from "../ui"
import { action, row } from "./common"

export function exportSession(id: string) {
  const dialog = modal(tr("导出会话日志"))
  const explanation = el(
    "p",
    "",
    tr(
      "主机会把本次会话、子会话和附件打包成 ZIP。文件未加密，可能含有私密对话、文件路径或凭据。请妥善保存，分享前逐项检查。",
    ),
  )
  const status = el("p", "muted", tr("此日志供查阅，不可作为会话恢复包。"))
  status.setAttribute("role", "status")
  let active: ReturnType<typeof ExportSession> | undefined
  const dismiss = action(tr("取消"), () => dialog.close())
  const save = action(
    tr("选择保存位置"),
    async () => {
      status.className = "muted"
      status.textContent = tr("正在导出会话日志…")
      active = ExportSession(id)
      try {
        if (await active) notify(tr("会话日志已保存"))
        dialog.close()
      } catch (error) {
        if (dialog.open) {
          status.className = "problem"
          status.textContent = errorText(error)
        }
      } finally {
        active = undefined
      }
    },
    "primary",
  )
  dialog.addEventListener("close", () => active?.cancel())
  dialog.append(explanation, status, row(dismiss, save))
  dialog.showModal()
}
