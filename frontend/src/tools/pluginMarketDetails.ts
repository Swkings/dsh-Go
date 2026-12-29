import type { HostPlugin } from "../../bindings/github.com/Swkings/dsh-Go/internal/dsh/models"
import { tr } from "../i18n"
import { maskSecrets } from "../privacy"
import type { ToolContext } from "../shell"
import { button, el, modal } from "../ui"
import { row } from "./common"
import { communityLink, copy } from "./communityActions"
import { webLink } from "./communityFeed"
import { categories, label, tags, withdrawn, type Entry } from "./pluginCatalog"
import { newerVersion } from "./pluginVersion"
import "./pluginMarket.css"

const noticeKey = "dsh-go.plugin-market-disclaimer-v1"

export function enterMarket(open: () => void) {
  let accepted = false
  try {
    accepted = localStorage.getItem(noticeKey) === "1"
  } catch {
    // Storage can be disabled. In that case ask again on the next visit.
  }
  if (accepted) {
    open()
    return
  }
  const dialog = modal(tr("插件市场风险提示与免责声明"))
  const cancel = button(tr("暂不进入"))
  cancel.onclick = () => dialog.close()
  const confirm = button(tr("我已阅读，进入市场"), undefined, "primary")
  confirm.onclick = () => {
    if (!dialog.open) return
    try {
      localStorage.setItem(noticeKey, "1")
    } catch {
      // The user did acknowledge this visit.
    }
    dialog.close()
    open()
  }
  dialog.append(
    el(
      "p",
      "market-disclaimer",
      tr(
        "第三方插件由各自的开发者提交和维护。收录、上架或通过自动检查不代表 DSH Go 官方推荐，也不保证插件的安全性、隐私保护或兼容性。插件内的外部链接、推广及付费服务不是 DSH Go 官方服务。\n\n插件可能联网、加载远程内容，或在其运行权限范围内读取、修改或传输数据。安装或更新前，请核对开发者、插件来源、所需权限和隐私说明。不要向不可信的插件提供密码、API 密钥或其他敏感信息，也不要通过不明链接登录或付款。\n\n第三方开发者依法对其插件及服务承担相应责任。本声明不限制用户依法享有的权利，也不免除 DSH Go 依法应承担的责任。发现异常时，请停用插件并通过项目反馈渠道提交插件名称、版本和问题描述。请勿附带密钥或未脱敏的日志。",
      ),
    ),
    row(cancel, confirm),
  )
  dialog.showModal()
  return dialog
}

export function features(entry: Entry) {
  const category = categories.get(entry.category)
  return [
    entry.official ? tr("官方") : "",
    category && label(category.title),
    ...entry.tags.map(id => label(tags.get(id)!.title)),
  ]
    .filter(Boolean)
    .join(" · ")
}

export type Inventory = Map<string, HostPlugin | null>

export function hostStatus(entry: Entry, inventory: Inventory) {
  const item = inventory.get(entry.name)
  if (item === null) return tr("主机列出了多个同名插件包，无法核对版本。")
  if (!item) return tr("主机未列出")
  const version = item.version
  const status = [
    item.installed ? tr("已安装") : "",
    version ? maskSecrets(version) : "",
    item.enabled ? tr("已启用") : tr("未启用"),
  ]
  if (item.installed && version) {
    if (withdrawn(item.name, version)) status.push(tr("此版本已下架，建议卸载"))
    else if (newerVersion(entry.version, version)) status.push(tr("有更新"))
  }
  if (item.issue === "incompatible-version") status.push(tr("主机报告版本不兼容"))
  if (item.issue === "unsupported-platform") status.push(tr("主机报告不支持此平台"))
  return status.filter(Boolean).join(" · ")
}

export function marketDetails(entry: Entry, ctx: ToolContext, inventory?: Inventory) {
  const dialog = modal(label(entry.title))
  dialog.classList.add("market-details")
  const source = entry.name + "@" + entry.version
  const npm = "https://www.npmjs.com/package/" + entry.name + "/v/" + encodeURIComponent(entry.version)
  const homepage = webLink(entry.homepage)
  const actions = row(
    copy(entry.name, tr("复制包名")),
    copy(source, tr("复制名称和版本")),
    communityLink(ctx, npm),
  )
  if (homepage && homepage !== npm) actions.append(communityLink(ctx, homepage))
  dialog.append(
    el("p", "muted", features(entry)),
    el("p", "", label(entry.summary)),
    el("code", "", source),
    el("p", "", tr("来源") + " · npm · " + tr("锁定版本") + " " + entry.version),
  )
  if (inventory) dialog.append(el("p", "", tr("当前主机") + " · " + hostStatus(entry, inventory)))
  dialog.append(el("p", "muted", tr("标签不代表兼容性。请在使用前核对平台要求、权限和来源。")), actions)
  dialog.showModal()
  return dialog
}
