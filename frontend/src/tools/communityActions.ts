import { Copy, ExternalLink } from "lucide"
import { OpenCommunityLink } from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { tr } from "../i18n"
import type { ToolContext } from "../shell"
import { button } from "../ui"

export function copy(text: string, label = tr("复制")) {
  const b = button(label, Copy)
  b.onclick = async () => {
    try {
      await navigator.clipboard.writeText(text)
      b.textContent = tr("已复制")
    } catch {
      b.textContent = tr("无法访问剪贴板，请选中文本手动复制")
    }
  }
  return b
}

export function communityLink(ctx: ToolContext, url: string, label?: string) {
  const host = new URL(url).hostname
  if (import.meta.env.MODE === "ohos") return copy(url, tr("复制链接") + " · " + host)
  const b = button(label || tr("打开 {0}", host), ExternalLink)
  b.onclick = async () => {
    try {
      await OpenCommunityLink(url)
    } catch {
      ctx.notify(tr("无法打开该链接。"))
    }
  }
  return b
}
