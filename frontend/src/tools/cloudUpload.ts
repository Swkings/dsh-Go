import { translatedLabels, tr, locale } from "../i18n"
import { Events } from "@wailsio/runtime"
import * as service from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { api } from "../api"
import { requestID } from "../requestID"
import { el, errorText, modal, notify } from "../ui"
import { action, row } from "./common"

export type UploadTarget = {
  id: string
  hostName: string
  signal: AbortSignal
  group: string
}

const issues = translatedLabels({
  UPLOAD_INVALID_NAME: "文件名不适用于远程工作区。请检查保留名称、特殊字符、末尾空格和文件名长度。",
  UPLOAD_READ_FAILED: "无法读取所选文件，请检查文件是否仍可访问。",
  UPLOAD_PICKER_FAILED: "无法打开文件选择器。",
  WORKSPACE_UPLOAD_TOO_LARGE: "单个文件不能超过 1 GiB。",
  WORKSPACE_UPLOAD_UNSUPPORTED: "当前主机未启用工作区上传。",
  UPLOAD_LIMIT: "文件超出了当前主机的传输上限。",
  UPLOAD_HOST_CHANGED: "当前主机已切换，未继续上传。",
  UPLOAD_WORKSPACE_CHANGED: "工作区已变化，请核对会话和目标目录。",
  UPLOAD_COMMIT_UNKNOWN: "无法确认主机是否已保存文件，请先检查该会话的工作区。",
})

export async function uploadTarget(signal?: AbortSignal): Promise<UploadTarget | null> {
  const target = await service.CloudUploadTarget()
  if (!target || signal?.aborted) return null
  const controller = new AbortController()
  const group = requestID()
  const watcher = api.watchCloud(target.id)
  const cancel = () => {
    controller.abort()
    void watcher.cancel()
  }
  const closed = () => {
    signal?.removeEventListener("abort", cancel)
    controller.abort()
    for (const button of document.querySelectorAll<HTMLButtonElement>("button[data-cloud-upload]")) {
      if (button.dataset.cloudUpload === group) button.hidden = true
    }
  }
  signal?.addEventListener("abort", cancel, { once: true })
  void watcher.then(closed, closed)
  return { ...target, signal: controller.signal, group }
}

export function cloudUpload(target: UploadTarget, sessionID: string, label: string) {
  const open = action(tr("上传文件"), () => {
    if (target.signal.aborted) return
    const dialog = modal(tr("上传到工作区"))
    const notice = el(
      "p",
      "muted",
      tr(
        "所选文件将按原始内容上传到会话的工作区根目录，同名文件由主机重命名。单个文件最大 1 GiB，主机可设置更小的上限。",
      ),
    )
    notice.setAttribute("aria-live", "polite")
    let cancel: (() => void) | undefined
    let committing = false
    let uncertain = false
    const close = dialog.querySelector("header button") as HTMLButtonElement
    const stop = action(tr("取消上传"), () => cancel?.())
    stop.hidden = true
    const start = action(
      tr("选择文件并上传"),
      async () => {
        const id = requestID()
        let cancelled = false
        start.hidden = true
        stop.hidden = false
        notice.textContent = tr("正在选择文件…")
        const off = Events.On("cloudUpload:progress", ({ data }) => {
          if (data.id !== id || cancelled) return
          committing = data.committing
          stop.hidden = close.disabled = committing
          notice.textContent = committing ? tr("正在等待主机确认…") : tr("已上传 {0}%", data.percent)
        })
        const pending = service.CloudUpload(target.id, sessionID, id)
        cancel = () => {
          cancelled = true
          void pending.cancel()
        }
        try {
          const file = await pending
          if (!file) {
            dialog.close()
            return
          }
          notice.textContent = tr("主机已保存 {0}（{1} 字节）。", file.path, file.bytes.toLocaleString(locale()))
        } catch (e) {
          const code = errorText(e)
          uncertain = code === "UPLOAD_COMMIT_UNKNOWN" || (committing && !issues[code])
          notice.className = "problem"
          notice.textContent =
            cancelled || uncertain
              ? tr("已停止等待。无法确认主机是否已保存文件，请在再次上传前检查工作区。")
              : (issues[code] ?? code)
        } finally {
          committing = false
          cancel = undefined
          close.disabled = false
          stop.hidden = true
          off()
        }
      },
      "primary",
    )
    const leave = () => {
      // The disconnect event may arrive on either side of the commit error.
      // Keep the warning visible even when the target page is torn down.
      if (committing || uncertain) notify(target.hostName + " · " + issues.UPLOAD_COMMIT_UNKNOWN)
      dialog.close()
    }
    target.signal.addEventListener("abort", leave, { once: true })
    dialog.oncancel = event => {
      if (close.disabled) event.preventDefault()
    }
    dialog.onclose = () => {
      target.signal.removeEventListener("abort", leave)
      cancel?.()
      dialog.remove()
    }
    dialog.append(el("p", "", target.hostName + " · " + label), notice, row(start, stop))
    dialog.showModal()
  })
  open.dataset.cloudUpload = target.group
  open.hidden = target.signal.aborted
  return open
}
