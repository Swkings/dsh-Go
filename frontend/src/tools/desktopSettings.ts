import { MonitorCog } from "lucide"
import {
  DesktopAutostart,
  DesktopCloseToTray,
  SetDesktopCloseToTray,
  SetDesktopAutostart,
} from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { commandKey, enterSends, setEnterSends } from "../composerKeys"
import { tr } from "../i18n"
import type { Tool } from "../shell"
import { button, el } from "../ui"
import { mountClientVersion } from "./clientVersion"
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
    root.append(panel, closePreference(), inputPreference())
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
    return mountClientVersion(root)
  },
}

function closePreference() {
  const panel = card(tr("窗口行为"))
  const label = el("label", "tool-row")
  const check = el("input", "desktop-close-to-tray")
  check.type = "checkbox"
  label.append(check, tr("关闭窗口时收进托盘"))
  const status = el("p", "muted")
  status.setAttribute("role", "status")
  const retry = button(tr("重新读取"))
  panel.append(label, status, retry)
  async function update(set?: boolean) {
    retry.hidden = true
    check.disabled = true
    status.className = "muted"
    status.textContent = set === undefined ? tr("正在读取…") : tr("正在执行操作…")
    try {
      const on = set === undefined ? await DesktopCloseToTray() : await SetDesktopCloseToTray(set)
      if (on === null) {
        label.remove()
        status.textContent = tr("当前桌面没有可用托盘，关闭窗口会退出客户端。")
        return
      }
      check.checked = on
      check.disabled = false
      status.textContent = tr("从托盘可以重新打开窗口。关闭此选项后，关闭窗口会退出客户端。")
    } catch {
      status.className = "problem"
      status.textContent = tr("无法读写关闭设置，请检查配置目录的权限。")
      retry.hidden = false
    }
  }
  retry.onclick = () => update()
  check.onchange = () => {
    const requested = check.checked
    check.checked = !requested
    void update(requested)
  }
  void update()
  return panel
}

function inputPreference() {
  const panel = card(
    tr("聊天输入"),
    tr("开启后，Enter 发送，Shift + Enter 换行。关闭后，Enter 换行，{0} + Enter 发送。", commandKey),
  )
  const label = el("label", "tool-row")
  const check = el("input", "desktop-enter-sends")
  check.type = "checkbox"
  check.checked = enterSends()
  label.append(check, tr("按 Enter 发送"))
  const problem = el("p", "problem")
  problem.setAttribute("role", "alert")
  check.onchange = () => {
    try {
      setEnterSends(check.checked)
      problem.textContent = ""
    } catch {
      check.checked = enterSends()
      problem.textContent = tr("无法保存键盘设置，请检查本机存储权限。")
    }
  }
  panel.append(label, problem)
  return panel
}
