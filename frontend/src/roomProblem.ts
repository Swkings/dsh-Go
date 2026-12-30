import { tr } from "./i18n"
import { errorText } from "./ui"

export function roomProblem(error: unknown) {
  const code = errorText(error)
  if (code.includes("companion/full-unavailable")) return tr("请直连支持完整伙伴预设的主机。")
  if (code.includes("companion/phone-bound")) return tr("这段对话使用手机记忆，请在原设备上继续。")
  if (code.includes("companion/wrong-session")) return tr("主机未确认这是伙伴对话。请重新打开列表。")
}
