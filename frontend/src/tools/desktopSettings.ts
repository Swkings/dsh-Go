import { MonitorCog } from "lucide"
import {
  DesktopAutostart,
  SetDesktopAutostart,
} from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { tr } from "../i18n"
import type { Tool } from "../shell"
import { button, el } from "../ui"
import { card, row } from "./common"

export const desktopSettings: Tool = {
  id: "desktop-settings",
  icon: MonitorCog,
  get label() {
    return tr("桌面设置")
  },
  get group() {
    return tr("个性化")
  },
  mount(root) {
    const panel = card(this.label, tr("只管理此客户端的登录项，不改变独立 Agent 主机的启动设置。"))
    const label = el("label", "tool-row")
    const check = el("input", "desktop-autostart")
    check.type = "checkbox"
    label.append(check, tr("登录时自动启动 DSH Go"))
    const status = el("p", "muted")
    status.setAttribute("role", "status")
    const refresh = button(tr("重新读取"))
    panel.append(label, status, row(refresh))
    root.append(panel)
    async function update(set?: boolean) {
      check.disabled = refresh.disabled = true
      status.className = "muted"
      status.textContent = set === undefined ? tr("正在读取…") : tr("正在执行操作…")
      try {
        const item = set === undefined ? await DesktopAutostart() : await SetDesktopAutostart(set)
        check.checked = item.on || item.needsApproval
        check.indeterminate = item.needsApproval
        check.disabled = !item.supported
        status.textContent = !item.supported
          ? tr("请使用已安装的桌面应用设置登录项。")
          : item.needsApproval
            ? tr("请在系统设置的登录项中批准 DSH Go，再重新读取。")
            : ""
      } catch (e) {
        status.className = "problem"
        status.textContent =
          (e instanceof Error ? e.message : String(e)) === "login-item/conflict"
            ? tr("此登录项属于其他安装，请先在系统设置中检查。")
            : tr("系统未应用自动启动设置，请检查系统权限后重试。")
      } finally {
        refresh.disabled = false
      }
    }
    check.onchange = () => {
      const requested = check.checked
      check.checked = !requested
      void update(requested)
    }
    refresh.onclick = () => update()
    void update()
  },
}
