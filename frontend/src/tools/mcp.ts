import { Cable } from "lucide"
import { api, type MCPServer, type MCPSettings } from "../api"
import { tr, translatedLabels } from "../i18n"
import { maskSecrets } from "../privacy"
import type { Tool } from "../shell"
import { button, el, modal } from "../ui"
import { field, row } from "./common"
import { probeResult, watchMCP } from "./mcpRuntime"

const errors = translatedLabels({
  "mcp/unavailable": "无法读取 MCP 配置，请检查主机版本和权限。",
  "mcp/read-only": "MCP 配置为只读。",
  "mcp/invalid": "请检查服务名称和地址。",
  "mcp/conflict": "主机上的设置已变更，请刷新后重新核对。",
  "mcp/rejected": "主机拒绝了更改",
  "mcp/unverified": "主机未确认操作结果。请刷新核对，不要重复提交。",
  "mcp/changed": "连接已更换，请重新打开「MCP 服务」。",
  "mcp/stale": "服务状态已改变，请重新核对。",
  "mcp/operation": "MCP 操作失败，请检查主机和服务配置。",
  "dsh/disconnected": "主机已断开，请重新连接。",
})

function validAddress(address: string) {
  if (!/^https?:\/\/[^/@?#\\\s]+(?:\/[^?#\\\s]*)?$/i.test(address)) return false
  try {
    const path = decodeURIComponent(new URL(address).pathname)
    return !path.includes("${") && maskSecrets(address) === address && maskSecrets(path) === path
  } catch {
    return false
  }
}

export const mcp: Tool = {
  id: "mcp",
  get label() {
    return tr("MCP 服务")
  },
  get group() {
    return tr("配置")
  },
  icon: Cable,
  requiresConnection: true,
  mount(root, ctx) {
    const settings = el("section", "tool-card mcp-settings")
    const refresh = button(tr("刷新"))
    const status = el("p", "muted")
    status.setAttribute("role", "status")
    const problem = el("p", "problem")
    problem.setAttribute("role", "alert")
    const entries = el("div", "tool-list")
    const runtime = el("div", "tool-list")
    const host = maskSecrets(ctx.host ?? "")
    settings.append(row(el("h3", "", tr("HTTP 服务配置")), el("small", "", host)), entries, status, problem)
    root.append(row(el("h2", "", this.label), refresh), settings, el("h3", "", tr("运行状态")), runtime)
    let connection: string | undefined
    let stop: (() => void) | undefined
    let active: HTMLDialogElement | undefined
    let closed = false

    async function run(
      kind: "load" | "write" | "runtime",
      task: (connection: string) => Promise<void>,
      panel?: ReturnType<typeof editor>,
    ) {
      const dialog = panel?.dialog
      if (closed || refresh.disabled || (dialog ? !dialog.open : active?.open)) return
      refresh.disabled = entries.inert = runtime.inert = true
      if (panel) {
        panel.body.inert = true
        panel.issue.textContent = ""
      }
      problem.textContent = ""
      status.textContent = ""
      const progress = panel?.progress ?? status
      const pending = kind === "load" ? tr("正在读取…") : tr("正在处理…")
      progress.textContent = pending
      try {
        const current = await api.promptConnection()
        if (closed || (dialog && !dialog.open)) return
        if (connection !== undefined && current !== connection) throw new Error("mcp/changed")
        connection = current
        await task(current)
      } catch (error) {
        if (closed) return
        const raw = error instanceof Error ? error.message : String(error)
        const fallback =
          kind === "load" ? "mcp/unavailable" : kind === "write" ? "mcp/unverified" : "mcp/operation"
        const code = errors[raw] ? raw : fallback
        const switched = code === "mcp/changed" || code === "dsh/disconnected"
        if (switched) {
          stop?.()
          stop = undefined
          runtime.replaceChildren()
        }
        const retry = panel?.dialog.open && (code === "mcp/invalid" || code === "mcp/rejected")
        if (!retry) dialog?.close()
        if (switched || kind === "load" || (kind === "write" && !retry)) entries.replaceChildren()
        const target = retry ? panel.issue : problem
        target.textContent =
          kind === "runtime" && code === "mcp/unavailable" ? errors["mcp/operation"] : errors[code]
      } finally {
        if (progress.textContent === pending) progress.textContent = ""
        if (panel) panel.body.inert = false
        refresh.disabled = entries.inert = runtime.inert = false
      }
    }

    function editor(title: string, submitLabel: string, creating = false, danger = false) {
      const dialog = (active = modal(title))
      dialog.classList.add("agent-config", creating ? "mcp-create" : "mcp-confirm")
      const body = el("div", "tool-list")
      if (host) body.append(el("strong", "", host))
      const content = el("div", "tool-list")
      const cancel = button(tr("取消"))
      cancel.onclick = () => dialog.close()
      const submit = button(submitLabel, undefined, danger ? "danger" : "primary")
      body.append(content, row(cancel, submit))
      const issue = el("p", "problem")
      issue.setAttribute("role", "alert")
      const progress = el("p", "muted")
      progress.setAttribute("role", "status")
      dialog.append(body, issue, progress)
      return { dialog, content, issue, submit, progress, body }
    }

    function update(
      task: (connection: string) => Promise<MCPSettings>,
      message: string,
      panel?: ReturnType<typeof editor>,
    ) {
      void run(
        "write",
        async current => {
          const next = await task(current)
          if (closed) return
          panel?.dialog.close()
          render(next)
          status.textContent = message
        },
        panel,
      )
    }

    function create(revision: number) {
      const panel = editor(tr("添加 MCP 服务"), tr("保存"), true)
      const { dialog, content, issue, submit } = panel
      const name = field(tr("名称"))
      const url = field(tr("服务地址"), "url")
      content.append(name, url, el("small", "", tr("新服务默认停用。请勿在地址中填写凭据。")))
      dialog.addEventListener(
        "close",
        () => {
          url.value = ""
        },
        { once: true },
      )
      submit.onclick = () => {
        const id = name.value.trim()
        const address = url.value.trim()
        if (!/^[A-Za-z0-9_-]{1,32}$/.test(id)) {
          issue.textContent = tr("名称需为 1 至 32 个英文字母、数字、下划线或连字符。")
          name.focus()
          return
        }
        if (!validAddress(address)) {
          issue.textContent = tr("请使用不含账号、查询参数、模板或片段的 HTTP 或 HTTPS 地址。")
          url.focus()
          return
        }
        update(c => api.createMCPServer(c, revision, id, address), tr("MCP 服务已添加，当前为停用状态。"), panel)
      }
      dialog.showModal()
      name.focus()
    }

    function confirm(title: string, label: string, target: string, remove = false) {
      const panel = editor(title, label, false, remove)
      const detail = remove
        ? tr("移除后，当前主机将不再加载此配置。")
        : tr("此操作会使用主机权限连接服务或启动服务器进程。请确认你信任该服务。")
      panel.content.append(el("strong", "", maskSecrets(target)), el("p", "", detail))
      panel.dialog.showModal()
      return panel
    }

    function controls(revision: number, server: MCPServer) {
      const { name, origin, enabled } = server
      const target = name + " · " + origin
      const toggle = button(enabled ? tr("停用") : tr("启用"), undefined, enabled ? "mcp-disable" : "mcp-enable")
      toggle.onclick = () => {
        if (enabled) {
          update(c => api.setMCPServerEnabled(c, revision, name, false), tr("MCP 服务已停用。"))
          return
        }
        const panel = confirm(tr("启用 MCP 服务？"), tr("启用"), target)
        panel.submit.onclick = () =>
          update(c => api.setMCPServerEnabled(c, revision, name, true), tr("MCP 服务已启用。"), panel)
      }
      const remove = button(tr("移除"), undefined, "danger mcp-remove")
      remove.onclick = () => {
        const panel = confirm(tr("移除 MCP 服务？"), tr("确认移除"), target, true)
        panel.submit.onclick = () =>
          update(c => api.removeMCPServer(c, revision, name), tr("MCP 服务已移除。"), panel)
      }
      return row(toggle, remove)
    }

    function render({ servers, writable, revision }: MCPSettings) {
      entries.replaceChildren()
      if (writable) {
        const add = button(tr("添加 MCP 服务"), undefined, "primary mcp-add")
        add.onclick = () => create(revision)
        entries.append(row(add))
      } else entries.append(el("small", "", errors["mcp/read-only"]))
      if (!servers.length) entries.append(el("p", "muted", tr("当前没有可在此管理的 HTTP 服务。")))
      for (const server of servers) {
        const item = row(
          el("strong", "", maskSecrets(server.name)),
          el("span", "muted", maskSecrets(server.origin)),
          el("small", "", server.enabled ? tr("已启用") : tr("已停用")),
        )
        item.classList.add("mcp-server")
        if (writable) item.append(controls(revision, server))
        entries.append(item)
      }
    }

    function operate(name: string, action: "probe" | "restart", configured: () => boolean) {
      const panel =
        action === "probe"
          ? confirm(tr("测试 MCP 连接？"), tr("测试连接"), name)
          : confirm(tr("重启 MCP 服务？"), tr("重启"), name)
      const { submit, dialog } = panel
      submit.onclick = () =>
        void run(
          "runtime",
          async current => {
            if (!configured()) throw new Error("mcp/stale")
            if (action === "probe") {
              const result = await api.probeMCPServer(current, name)
              if (closed || !dialog.open) return
              dialog.close()
              active = probeResult(name, result)
            } else {
              await api.restartMCPServer(current, name)
              if (closed) return
              dialog.close()
              status.textContent = tr("主机已接受重启请求。")
            }
          },
          panel,
        )
    }

    function load() {
      void run("load", async current => {
        stop?.()
        stop = watchMCP(runtime, operate)
        const next = await api.mcpSettings(current)
        if (!closed) render(next)
      })
    }
    refresh.onclick = load
    load()
    return () => {
      closed = true
      stop?.()
      active?.close()
    }
  },
}
