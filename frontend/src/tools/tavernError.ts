import { tr } from "../i18n"
import { errorText, notify } from "../ui"
import { action } from "./common"

// ArkWeb can receive a native file error containing the private staging path.
// Only known codes and HTTP status numbers belong in a user-facing message.
export function tavernError(error: unknown) {
  if (import.meta.env.MODE !== "ohos") return errorText(error)
  const code = error instanceof Error ? error.message : String(error)
  switch (code) {
    case "ohos/bridge-unavailable":
    case "ohos/unsupported":
    case "ohos/encoding":
    case "ohos/invalid-response":
    case "ohos/invalid-arguments":
      return errorText(error)
    case "share/dialog":
      return tr("无法打开文件选择器。")
    case "share/read":
      return tr("无法读取所选文件，请检查文件是否仍可访问。")
    case "share/write":
      return tr("无法保存文件，请检查可用空间和写入权限。")
    case "tavern/no-header":
    case "tavern/invalid-card":
    case "tavern/unsupported-card":
    case "tavern/invalid-jsonl":
    case "tavern/invalid-utf8":
      return tr("文件校验失败")
    case "tavern/chat-busy":
      return tr("会话正在处理另一项操作，请稍后重试。")
    case "tavern/invalid-endpoint":
    case "tavern/https-required":
    case "tavern/model-unreachable":
      return tr("请检查模型地址、名称和密钥。")
    case "tavern/invalid-model-reply":
    case "tavern/stream-interrupted":
      return tr("操作未完成（{0}）", code)
  }
  const http = /^tavern\/model-http-(\d{3})$/.exec(code)
  if (http) return tr("操作未完成（{0}）", "HTTP " + http[1])
  return tr("酒馆操作失败，请检查数据后重试。")
}

export const tavernAction: typeof action = (label, run, style) => {
  if (import.meta.env.MODE !== "ohos") return action(label, run, style)
  return action(
    label,
    async () => {
      try {
        await run()
      } catch (error) {
        notify(tavernError(error))
      }
    },
    style,
  )
}
