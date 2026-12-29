import { PreviewPluginArchive } from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { button, el, errorText } from "../ui"
import { withdrawn } from "./pluginCatalog"
import type { Inventory } from "./pluginMarketDetails"

function failure(error: unknown) {
  const code = errorText(error)
  if (code.includes("share/dialog")) return tr("无法打开文件选择器。")
  if (code.includes("share/read")) return tr("无法读取所选文件，请检查文件是否仍可访问。")
  if (code.includes("plugin-archive/cleanup")) return tr("无法清理插件包的临时副本。")
  if (code.includes("plugin-archive/too-large"))
    return tr("插件包超限。压缩包最大 32 MiB，解压后最大 128 MiB，清单最大 128 KiB。")
  if (code.includes("plugin-archive/invalid"))
    return tr("插件包格式无效。请选择含有 dsh.bundle 声明的 .tgz 文件。")
  return tr("无法预览此文件，请检查文件类型和访问权限。")
}

// Compare locally against the list the user already requested. Never send
// the archive, its name or its version to a connected Host.
export function archiveCheck() {
  const panel = el("details", "market-filters market-archive")
  const pick = button(tr("选择 .tgz 文件"))
  const result = el("div")
  result.setAttribute("role", "status")
  panel.append(
    el("summary", "", tr("检查本地插件包")),
    el("p", "muted", tr("仅检查归档结构和根清单，不上传、安装或执行插件。未验证来源、签名或依赖项。")),
    pick,
    result,
  )
  const match = el("p")
  let inventory: Inventory | undefined
  let name = ""
  function compare(current: Inventory | undefined) {
    inventory = current
    if (!name) return
    const item = current?.get(name)
    if (item === null) match.textContent = tr("主机列出了多个同名插件包，无法核对版本。")
    else if (item?.archiveConflict) match.textContent = tr("主机已占用此包名，安装同名包可能替换现有依赖项。")
    else if (item) match.textContent = tr("主机有同名记录，但插件包缺失。")
    else match.textContent = current ? tr("主机未列出") : tr("尚未核对主机。")
    match.className = item === null || item?.archiveConflict ? "problem" : "muted"
  }
  pick.onclick = async () => {
    pick.disabled = true
    name = ""
    result.replaceChildren(el("p", "muted", tr("正在检查")))
    try {
      const info = await PreviewPluginArchive()
      result.replaceChildren()
      if (!info || !panel.isConnected || !panel.open) return
      name = info.name
      result.append(el("code", "", maskSecrets(name + "@" + info.version)))
      if (withdrawn(name, info.version)) result.append(el("p", "problem", tr("此版本已下架，请勿安装。")))
      result.append(
        info.installScripts
          ? el("p", "problem", tr("根清单声明了安装脚本。"))
          : el("p", "muted", tr("根清单未声明安装脚本。")),
        match,
      )
      compare(inventory)
    } catch (error) {
      result.replaceChildren(el("p", "problem", failure(error)))
    } finally {
      pick.disabled = false
    }
  }
  panel.ontoggle = () => {
    if (!panel.open) {
      name = ""
      result.replaceChildren()
    }
  }
  return { panel, compare }
}
