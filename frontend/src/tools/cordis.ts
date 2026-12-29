import {
  CordisInventory,
  RemoveCordisPlugin,
  StopCordisPlugin,
} from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { CordisPlugin } from "../../bindings/github.com/Swkings/dsh-Go/internal/dsh/models"
import { api, subscribe } from "../api"
import { tr, translatedLabels } from "../i18n"
import { maskSecrets } from "../privacy"
import type { ToolContext } from "../shell"
import { button, el, modal } from "../ui"
import { card, row } from "./common"

const states = translatedLabels({
  "awaiting-approval": "待确认",
  starting: "正在启动…",
  running: "运行中",
  failed: "运行失败",
  idle: "未运行",
})
const failures = translatedLabels({
  approval: "没有获得运行许可",
  "host-load": "后台部分没能启动",
  "host-apply": "后台部分没能启动",
  "client-load": "界面没能加载",
  "client-apply": "界面没能加载",
  "client-render": "界面显示出错",
})
const outcomes = translatedLabels({
  removed: "已移除",
  missing: "插件已经不在了",
  stopped: "已停止",
  "not-running": "未运行",
})
const errors = translatedLabels({
  "cordis/unsupported": "此连接不支持 Cordis。请使用主机所有者的直连方式。",
  "cordis/unavailable": "没能读取插件",
  "cordis/denied": "主机拒绝了 Cordis 请求。",
  "cordis/no-session": "这个对话已经不在了",
  "cordis/stale": "状态已变更，请刷新后重新核对。",
  "cordis/unverified": "主机未确认操作结果。请刷新核对，不要重复提交。",
  "cordis/changed": "连接已更换，请重新打开「插件」。",
  "dsh/disconnected": "主机已断开，请重新连接。",
})

export function mountCordis(root: HTMLElement, ctx: ToolContext, search: HTMLInputElement) {
  const status = el("p", "muted")
  status.setAttribute("role", "status")
  const problem = el("p", "problem")
  problem.setAttribute("role", "alert")
  const live = el("p", "muted")
  const list = el("div", "tool-list")
  root.replaceChildren(
    el("p", "muted", tr("主机重启会清空动态插件。运行审批和插件界面请使用 DSH 网页版。")),
    status,
    problem,
    live,
    list,
  )
  const titles = new Map<string, string>()
  let plugins: CordisPlugin[] | undefined
  let connection: string | undefined
  let unsubscribe: (() => void) | undefined
  let pending: { dialog: HTMLDialogElement; revision: string; confirm: HTMLButtonElement } | undefined
  let closed = false
  let busy = false
  let queued = false

  function owner(p: CordisPlugin) {
    return [titles.get(p.agentId), p.agentId].filter(Boolean).join(" · ")
  }

  function render(p: CordisPlugin) {
    const halves = p.host ? (p.client ? tr("后台和界面") : tr("仅后台")) : p.client ? tr("仅界面") : ""
    const item = card(p.name, [states[p.status], halves, tr("{0} 个版本", p.versions)].filter(Boolean).join(" · "))
    if (p.purpose) item.append(el("p", "", p.purpose))
    if (p.failure) item.append(el("p", "problem", failures[p.failure]))
    item.append(el("small", "muted", [p.pluginId, owner(p)].join(" · ")))
    const stop = button(tr("停止"))
    stop.disabled = !p.running || !p.revision
    stop.onclick = () => ask(p, false)
    const remove = button(tr("移除"), undefined, "danger")
    remove.disabled = !p.revision
    remove.onclick = () => ask(p, true)
    item.append(row(stop, remove))
    list.append(item)
  }

  function filter() {
    if (!plugins) return
    list.replaceChildren()
    const query = search.value.trim().toLowerCase()
    const groups: CordisPlugin[][] = [[], []]
    for (const p of plugins) {
      if (p.name.toLowerCase().includes(query)) groups[p.agentId === ctx.sessionID ? 0 : 1].push(p)
    }
    const rank = (p: CordisPlugin) => (p.status === "awaiting-approval" ? 0 : 1)
    groups.forEach((items, index) => {
      if (groups.every(group => group.length)) list.append(el("h2", "", index ? tr("其他对话") : tr("当前对话")))
      items.sort((a, b) => rank(a) - rank(b)).forEach(render)
    })
    if (!list.childElementCount)
      list.append(el("p", "muted", plugins.length ? tr("没有匹配的插件") : tr("还没有动态插件")))
  }

  function ask(p: CordisPlugin, remove: boolean) {
    if (closed || busy || pending || !plugins?.includes(p)) return
    const dialog = modal(remove ? tr("移除「{0}」？", p.name) : tr("停止「{0}」？", p.name))
    const cancel = button(tr("取消"))
    cancel.onclick = () => dialog.close()
    const confirm = button(remove ? tr("移除") : tr("停止"), undefined, "danger")
    pending = { dialog, revision: p.revision, confirm }
    dialog.addEventListener("close", () => {
      if (pending?.dialog === dialog) pending = undefined
    })
    confirm.onclick = () => {
      if (!busy && dialog.open) void run({ plugin: p, dialog, remove })
    }
    dialog.append(
      el("p", "muted", [maskSecrets(ctx.host ?? ""), p.pluginId, owner(p)].filter(Boolean).join(" · ")),
      el("p", "", remove ? tr("会停止插件并删除全部版本。") : tr("会停止插件，保留全部版本。")),
      el("p", "", tr("{0} 个版本", p.versions)),
      el("p", "", tr("待确认的运行请求会取消。主机会将这次操作告知所属对话的模型。")),
      row(cancel, confirm),
    )
    dialog.showModal()
  }

  async function refresh() {
    if (busy) queued = true
    else await run()
  }

  async function run(change?: { plugin: CordisPlugin; dialog: HTMLDialogElement; remove: boolean }) {
    if (closed) return
    busy = list.inert = true
    if (pending) pending.confirm.disabled = true
    if (!plugins) status.textContent = tr("正在读取插件…")
    problem.textContent = ""
    try {
      const current = await api.promptConnection()
      if (closed || (change && !change.dialog.open)) return
      if (connection !== undefined && current !== connection) throw new Error("cordis/changed")
      connection = current
      if (change) {
        change.dialog.close()
        status.textContent = tr("正在处理…")
      }
      const panel = change
        ? await (change.remove ? RemoveCordisPlugin : StopCordisPlugin)(connection, change.plugin.revision)
        : await CordisInventory(connection)
      if (closed) return
      plugins = panel.plugins ?? []
      if (pending?.dialog.open && !plugins.some(p => p.revision === pending?.revision)) {
        pending.dialog.close()
        problem.textContent = errors["cordis/stale"]
      }
      if (change && !outcomes[panel.outcome ?? ""]) throw new Error("cordis/unverified")
      if (panel.outcome) status.textContent = outcomes[panel.outcome]
      else if (!unsubscribe) status.textContent = ""
      filter()
      if (!unsubscribe) {
        live.textContent = ""
        unsubscribe = subscribe("cordis", { connection }, refresh, () => {
          if (closed) return
          unsubscribe = undefined
          live.textContent = tr("无法自动更新，请手动刷新。")
        })
      }
      // Session titles are optional. An archived owner may no longer be listed.
      if (plugins.some(p => !titles.has(p.agentId))) {
        const sessions = await api.sessions().catch(() => [])
        if (closed) return
        if (current !== (await api.promptConnection())) throw new Error("cordis/changed")
        if (closed) return
        for (const p of plugins) titles.set(p.agentId, "")
        for (const s of sessions) {
          if (titles.has(s.sessionId)) titles.set(s.sessionId, maskSecrets(s.title.trim()))
        }
        filter()
      }
    } catch (error) {
      if (closed) return
      const code = error instanceof Error ? error.message : String(error)
      problem.textContent = errors[code] ?? errors[change ? "cordis/unverified" : "cordis/unavailable"]
      status.textContent = ""
      plugins = undefined
      queued = false
      pending?.dialog.close()
      unsubscribe?.()
      unsubscribe = undefined
      list.replaceChildren()
    } finally {
      busy = list.inert = false
      if (pending) pending.confirm.disabled = false
      if (queued && !closed) {
        queued = false
        void refresh()
      }
    }
  }

  void refresh()
  return {
    refresh,
    filter,
    close() {
      closed = true
      pending?.dialog.close()
      unsubscribe?.()
    },
  }
}
