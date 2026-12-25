import { tr, locale } from "../i18n"
import { MonitorSmartphone } from "lucide"
import { Logins, LogoutDevice } from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { LoginDevice, LogoutReceipt } from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/models"
import type { Tool } from "../shell"
import { el, errorText } from "../ui"
import { action, card, confirmAction, row } from "./common"

const rank = (d: LoginDevice) => (d.current ? 0 : d.live ? 1 : 2)
const displayName = (d: LoginDevice) => d.model || d.browserName || d.platform || d.kind

function outcome(result: LogoutReceipt) {
  if (result.status === "rejected") {
    if (result.reason === "in-progress") return tr("主机正在处理此设备的注销请求")
    if (result.reason === "not-found") return tr("主机已找不到此设备")
    return tr("主机拒绝了注销请求")
  }
  const status = result.status === "completed" ? tr("已注销") : tr("主机未能确认全部注销")
  const issuers = (result.issuers ?? []).map(entry => entry.issuer + " · " + entry.state)
  return [status, ...issuers].join("，")
}

export const logins: Tool = {
  id: "logins",
  get label() {
    return tr("已登录设备")
  },
  icon: MonitorSmartphone,
  get group() {
    return tr("连接")
  },
  requiresConnection: true,
  mount(root) {
    let timer: number | undefined
    let generation = 0
    let disposed = false
    const busy = new Set<string>()
    const devices = el("div", "tool-list")
    const notice = el("p", "muted")
    notice.setAttribute("role", "status")
    root.append(row(el("strong", "", tr("当前 DSH 主机")), action(tr("刷新"), read)), notice, devices)
    function signOut(host: string, device: LoginDevice) {
      const name = displayName(device)
      confirmAction(tr("注销 {0}？", name), tr("该设备需要重新登录才能继续连接这台主机。"), async () => {
        if (disposed || busy.has(device.id)) return
        busy.add(device.id)
        try {
          const result = await LogoutDevice(host, device.id)
          notice.textContent = name + " · " + outcome(result)
        } catch (e) {
          notice.textContent = tr("{0} · 注销结果未确认，{1}", name, errorText(e))
        } finally {
          busy.delete(device.id)
          // One issuer may already have revoked credentials, even on failure.
          if (!disposed) await read()
        }
      })
    }
    async function read() {
      clearTimeout(timer)
      const epoch = ++generation
      try {
        const directory = await Logins()
        if (epoch !== generation) return
        devices.replaceChildren()
        if (!directory) {
          devices.append(el("p", "muted", tr("当前主机未提供登录设备管理。")))
          return
        }
        const sorted = (directory.devices ?? []).sort((a, b) => rank(a) - rank(b) || b.lastLoginAt - a.lastLoginAt)
        if (!sorted.length) devices.append(el("p", "muted", tr("主机暂无登录记录")))
        for (const device of sorted) {
          const name = displayName(device)
          const about = [
            device.current ? tr("本机") : device.live ? tr("在线") : "",
            device.platform !== name && device.platform,
            device.platformVersion,
            device.browserName !== name && device.browserName,
            device.lastLoginAt && tr("最近登录 {0}", new Date(device.lastLoginAt).toLocaleString(locale())),
          ].filter(Boolean)
          const item = card(name, about.join(" · "))
          if (!device.secure) item.append(el("p", "problem", tr("此设备的连接未受保护")))
          if (!device.current) {
            const logout = action(tr("注销设备"), () => signOut(directory.hostId, device), "danger")
            logout.disabled = busy.has(device.id)
            item.append(logout)
          }
          devices.append(item)
        }
        timer = window.setTimeout(read, directory.pollIntervalMs)
      } catch (e) {
        if (epoch === generation) devices.replaceChildren(el("p", "problem", errorText(e)))
      }
    }
    void read()
    return () => {
      disposed = true
      generation++
      clearTimeout(timer)
    }
  },
}
