import { api, subscribe } from "../api"
import { tr, translatedLabels } from "../i18n"
import { maskSecrets } from "../privacy"
import { button, el, modal } from "../ui"
import { card, row } from "./common"

interface Runtime {
  name: string
  configured: boolean
  status: {
    state: string
    toolCount?: number
    reason?: string
    result?: { closeConfirmed: boolean; cleanupFailed: boolean }
  }
}

const states = translatedLabels({
  closed: "连接已断开",
  "waiting-credentials": "等待凭据",
  "waiting-authorization": "等待授权",
  connecting: "正在连接",
  connected: "已连接",
  reconnecting: "正在重连",
  failed: "连接失败",
  disabled: "已停用",
})
const reasons = translatedLabels({
  expired: "已过期",
  missing: "缺少凭据",
  rejected: "已拒绝",
  binding: "凭据绑定不匹配",
  scope: "权限范围不符",
  "gave-up": "重试次数已用尽",
  "reconnect-disabled": "已停用自动重连",
  "unclosed-generation": "上一次连接尚未释放",
  load: "加载失败",
  cleanup: "清理失败",
})

export function watchMCP(
  list: HTMLElement,
  operate: (name: string, action: "probe" | "restart", configured: () => boolean) => void,
) {
  let closed = false
  let configured = new Map<string, symbol>()
  list.replaceChildren(el("p", "muted", tr("正在同步…")))
  const cancel = subscribe<Runtime[]>(
    "mcpManager/watch",
    {},
    servers => {
      if (closed) return
      const next = new Map<string, symbol>()
      list.replaceChildren()
      for (const server of servers) {
        const { name, status } = server
        const detail = [
          states[status.state] ?? tr("未知状态"),
          status.reason && reasons[status.reason],
          status.toolCount == null ? "" : tr("{0} 个工具", status.toolCount),
        ]
        const item = card(maskSecrets(name), detail.filter(Boolean).join(" · "))
        item.classList.add("mcp-runtime")
        if (status.result?.closeConfirmed === false) item.append(el("p", "problem", tr("主机未确认连接已释放。")))
        if (status.result?.cleanupFailed) item.append(el("p", "problem", tr("清理失败")))
        if (server.configured) {
          // Status updates keep the pending confirmation valid. Removing
          // and re-adding a service under the same name requires a new one.
          const identity = configured.get(name) ?? Symbol()
          next.set(name, identity)
          const current = () => configured.get(name) === identity
          const probe = button(tr("测试连接"), undefined, "mcp-probe")
          const restart = button(tr("重启"), undefined, "mcp-restart")
          probe.onclick = () => operate(name, "probe", current)
          restart.onclick = () => operate(name, "restart", current)
          item.append(row(probe, restart))
        }
        list.append(item)
      }
      configured = next
      if (!servers.length) list.append(el("p", "muted", tr("当前主机没有 MCP 服务")))
    },
    () => {
      if (closed) return
      configured.clear()
      list.replaceChildren(el("p", "problem", tr("无法读取 MCP 运行状态。")))
    },
  )
  return () => {
    closed = true
    configured.clear()
    cancel()
  }
}

export function probeResult(name: string, result: Awaited<ReturnType<typeof api.probeMCPServer>>) {
  const d = modal(result.ok ? tr("连接成功") : tr("连接失败"))
  d.classList.add("mcp-result")
  const stage = result.stage === "list" ? tr("获取工具列表") : result.stage === "connect" ? tr("连接服务") : ""
  d.append(el("p", "", tr("耗时 {0} ms · {1}", Math.round(result.durationMs), stage || maskSecrets(name))))
  if (result.toolNames.length) d.append(el("pre", "", result.toolNames.map(maskSecrets).join("\n")))
  if (result.truncated) d.append(el("p", "muted", tr("工具列表仅显示部分结果。")))
  if (!result.closeConfirmed) d.append(el("p", "problem", tr("主机未确认测试连接已释放")))
  if (result.cleanupFailed) d.append(el("p", "problem", tr("主机未能清理测试连接。")))
  d.showModal()
  return d
}
