import { tr, locale, translatedLabels } from "../i18n"
import { Events } from "@wailsio/runtime"
import { ImportDeepSeek } from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { requestID } from "../requestID"
import { el, errorText, modal } from "../ui"
import { action, row } from "./common"

export interface Limits {
  account: boolean
  maxUploadBytes: number
  maxSessions: number
}

const failures = translatedLabels({
  unsupported: "这台主机不支持导入 DeepSeek 对话",
  busy: "主机上已经有一个导入在进行，稍后再试",
  "signed-out": "主机上没有登录 DeepSeek 账号，或这个账号没有对话",
  "no-chat-account": "主机上没有登录 DeepSeek 账号，或这个账号没有对话",
  "no-chat-user": "主机上没有登录 DeepSeek 账号，或这个账号没有对话",
  "export-timeout": "DeepSeek 导出太久没完成，请稍后再试",
  "account-request-failed": "没能从 DeepSeek 拿到导出，请稍后再试",
  "export-failed": "没能从 DeepSeek 拿到导出，请稍后再试",
  "download-failed": "没能从 DeepSeek 拿到导出，请稍后再试",
  "too-large": "文件太大，超过了主机允许的上限",
  "unreadable-archive": "无法读取所选文件，请检查文件是否仍可访问。",
  "invalid-archive": "这不是 DeepSeek 导出的 ZIP，或者文件损坏了",
  "missing-manifest": "这不是 DeepSeek 导出的 ZIP，或者文件损坏了",
  "missing-index": "这不是 DeepSeek 导出的 ZIP，或者文件损坏了",
  "unsupported-version": "这不是 DeepSeek 导出的 ZIP，或者文件损坏了",
  "no-conversations": "导出里没有对话",
  "workspace-not-found": "这个工作区已经不在了",
  interrupted: "连接断了，已导入的对话会保留，可以再导一次",
})

export function importDialog(workspace: string, title: string, limits: Limits) {
  const dialog = modal(tr("导入 DeepSeek 对话"))
  const status = el(
    "p",
    "muted",
    tr(
      "将导入至当前主机的「{0}」。每次最多 {1} 个对话，归档上限 {2} MiB。",
      title,
      limits.maxSessions,
      Math.floor(limits.maxUploadBytes / 1048576),
    ),
  )
  const actions = row(action(tr("选择 ZIP 并上传"), () => start(false), "primary"))
  if (limits.account) actions.append(action(tr("从主机已登录的账号导入"), () => start(true)))
  const warning = el("p", "", tr("取消或关闭窗口将中断导入，已写入的会话会保留。"))
  dialog.append(status, warning, actions)
  dialog.showModal()
  async function start(account: boolean) {
    const id = requestID()
    const off = Events.On("import:" + id, ({ data }) => {
      if (data.type === "export") status.textContent = tr("正在导出 · {0}", data.state)
      if (data.type === "download")
        status.textContent = tr("已下载 {0} 字节", data.received.toLocaleString(locale()))
      if (data.type === "progress") status.textContent = tr("正在导入 {0} / {1}", data.done, data.total)
    })
    const call = ImportDeepSeek(id, workspace, locale(), account)
    let cancelled = false
    const cancel = () => {
      cancelled = true
      void call.cancel()
    }
    dialog.addEventListener("close", cancel, { once: true })
    actions.replaceChildren(action(tr("取消导入"), cancel))
    status.textContent = tr("等待主机响应…")
    try {
      const result = await call
      if (!result) {
        dialog.close()
        return
      }
      status.textContent = tr(
        "已导入 {0} 个会话，跳过 {1} 个，超过上限 {2} 个。",
        result.sessionIds.length,
        result.skipped.length,
        result.omittedByLimit,
      )
      for (const item of result.skipped)
        dialog.append(el("p", "muted", (item.title || item.conversationId) + " · " + item.reason))
      warning.remove()
    } catch (e) {
      const reason = errorText(e).replace(/^deepseekChatImport\//, "")
      status.textContent = cancelled
        ? tr("已取消，已导入的对话会保留")
        : failures[reason] || tr("导入失败，请重试")
    } finally {
      off()
      dialog.removeEventListener("close", cancel)
      actions.replaceChildren(action(tr("关闭"), () => dialog.close()))
    }
  }
}
