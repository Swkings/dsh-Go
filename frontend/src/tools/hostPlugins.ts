import {
  ReadHostPlugins,
  SetHostPlugin,
} from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { HostPlugin, HostPlugins } from "../../bindings/github.com/Swkings/dsh-Go/internal/dsh/models"
import { api, subscribe } from "../api"
import { tr, translatedLabels } from "../i18n"
import { maskSecrets } from "../privacy"
import type { ToolContext } from "../shell"
import { button, el, modal } from "../ui"
import { withdrawn } from "./pluginCatalog"
import { card, row } from "./common"

type View =
  | { kind: "bundle" | "plugin"; search: HTMLInputElement }
  | { kind: "bot"; reload: () => Promise<void> }

const errors = translatedLabels({
  "plugins/unavailable": "没能读取插件",
  "plugins/denied": "主机拒绝了更改",
  "plugins/stale": "状态已变更，请刷新后重新核对。",
  "plugins/changed": "连接已更换，请重新打开「插件」。",
  "plugins/unverified": "主机未确认操作结果。请刷新核对，不要重复提交。",
  "plugins/busy": "正在更改其他插件，请稍后刷新。",
  "dsh/disconnected": "主机已断开，请重新连接。",
})

function resultMessage(result: HostPlugins, enabled: boolean) {
  let label: string
  switch (result.application) {
    case "applied":
      label = enabled ? tr("已启用") : tr("已停用")
      break
    case "restart-required":
      label = tr("主机需要重启才能生效")
      break
    case "overridden":
      label = tr("设置已保存，但更高优先级的配置覆盖了这项更改。")
      break
    case "failed":
      label = tr("主机未能应用插件设置。")
      break
    case "cancelled":
      label = tr("已取消")
      break
    default:
      throw new Error("plugins/unverified")
  }
  return [label, result.issue].filter(Boolean).join(" · ")
}

// The Bot shortcut uses the same host, target verification and readback as
// the plugin list. A repeated module name is not a unique Loader entry.
export function mountHostPlugins(root: HTMLElement, ctx: ToolContext, view: View) {
  const status = el("small", "muted")
  status.setAttribute("role", "status")
  const problem = el("small", "problem")
  problem.setAttribute("role", "alert")
  const live = el("small", "muted")
  const list = el("div", view.kind === "bot" ? "tool-row" : "tool-list")
  root.replaceChildren(status, problem, live, list)
  if (view.kind === "bundle") {
    const market = button(tr("插件市场"))
    market.onclick = () => ctx.open("plugin-market")
    root.prepend(market)
  }
  let connection: string | undefined
  let bundles = view.kind !== "plugin"
  let items: HostPlugin[] | undefined
  let pending: { dialog: HTMLDialogElement; revision: string; confirm: HTMLButtonElement } | undefined
  let stop: (() => void) | undefined
  let timer: number | undefined
  let closed = false
  let busy = false
  let queued = false
  let stale = false

  function control(p: HostPlugin) {
    const label = view.kind === "bot"
      ? p.enabled ? tr("停用插件") : tr("启用插件")
      : p.enabled ? tr("停用") : tr("启用")
    const toggle = button(label)
    toggle.disabled = stale
    toggle.onclick = () => {
      if (busy || stale || pending || closed || !items?.includes(p)) return
      const dialog = modal(label + " " + p.name + "？")
      const cancel = button(tr("取消"))
      cancel.onclick = () => dialog.close()
      const confirm = button(tr("确定"), undefined, "danger")
      confirm.onclick = () => {
        if (!busy && dialog.open) void run({ item: p, dialog })
      }
      pending = { dialog, revision: p.revision, confirm }
      dialog.addEventListener("close", () => {
        if (pending?.dialog === dialog) pending = undefined
      })
      const risk = view.kind === "bot"
        ? tr("将更改本主机上所有设备的 DS Bot 可用性。")
        : tr("将修改当前主机的插件配置。")
      const details = [maskSecrets(ctx.host ?? ""), bundles ? tr("插件包") : tr("加载项"), p.id, p.version]
      dialog.append(el("p", "muted", details.filter(Boolean).join(" · ")), el("p", "", risk), row(cancel, confirm))
      dialog.showModal()
    }
    return toggle
  }

  function filter() {
    if (!items) return
    list.replaceChildren()
    if (view.kind === "bot") {
      if (items.length === 1 && items[0].revision) list.append(control(items[0]))
      return
    }
    const query = view.search.value.trim().toLowerCase()
    for (const p of items) {
      if (![p.name, p.id].some(s => s.toLowerCase().includes(query))) continue
      const details = bundles ? [p.version, p.description] : [p.id, p.fiberPhase]
      const item = card(p.name, details.filter(Boolean).join(" · "))
      const controls = row(el("span", "muted", p.enabled ? tr("已启用") : tr("未启用")))
      if (p.revision) controls.append(control(p))
      else {
        const reason = p.readOnlyReason
        const label = reason === "not-installed" ? tr("尚未安装") : [tr("只读"), reason].filter(Boolean).join(" · ")
        controls.append(el("span", "muted", label))
      }
      if (bundles && p.installed && withdrawn(p.name, p.version))
        item.append(el("p", "problem", tr("此版本已下架，建议卸载")))
      if (p.issue) item.append(el("small", "problem", p.issue))
      item.append(controls)
      list.append(item)
    }
    if (!list.childElementCount) list.append(el("p", "muted", tr("没有匹配的插件")))
  }

  function changed() {
    if (closed) return
    clearTimeout(timer)
    timer = window.setTimeout(() => {
      if (busy) queued = true
      else void run()
    }, 300)
  }

  async function run(change?: { item: HostPlugin; dialog: HTMLDialogElement }) {
    if (closed || busy) return
    busy = list.inert = true
    if (pending) pending.confirm.disabled = true
    if (!items) status.textContent = tr("正在读取插件…")
    try {
      const key = await api.promptConnection()
      if (closed || (change && !change.dialog.open)) return
      if (connection !== undefined && key !== connection) throw new Error("plugins/changed")
      connection = key
      if (!stop) {
        live.textContent = ""
        stop = subscribe("plugins", { connection }, changed, () => {
          if (closed) return
          stop = undefined
          live.textContent = tr("无法自动更新，请手动刷新。")
        })
      }
      if (change) {
        change.dialog.close()
        status.textContent = tr("正在处理…")
        const item = change.item
        const result = await SetHostPlugin(key, bundles, item.revision, !item.enabled)
        if (closed) return
        const label = resultMessage(result, !item.enabled)
        if (view.kind === "bot") {
          ctx.notify(label)
          await view.reload()
          return
        }
        items = result.items ?? []
        status.textContent = item.name + " · " + label
      } else {
        bundles = view.kind !== "plugin"
        let rows = (await ReadHostPlugins(key, bundles)).items ?? []
        if (closed) return
        if (view.kind === "bot") {
          rows = rows.filter(p => p.name === "ds-bot" && p.installed)
          if (!rows.length) {
            bundles = false
            const entries = await ReadHostPlugins(key, false)
            if (closed) return
            rows = (entries.items ?? []).filter(p => p.name === "ds-bot")
          }
        }
        if (!items) status.textContent = ""
        items = rows
      }
      stale = false
      problem.textContent = ""
      if (pending?.dialog.open && !items.some(p => p.revision === pending?.revision)) {
        pending.dialog.close()
        problem.textContent = errors["plugins/stale"]
      }
      filter()
    } catch (error) {
      if (closed) return
      const code = error instanceof Error ? error.message : String(error)
      const reason = errors[code] ?? errors[change ? "plugins/unverified" : "plugins/unavailable"]
      problem.textContent = view.kind === "bot" ? tr("插件管理不可用 · {0}", reason) : reason
      status.textContent = ""
      stale = true
      pending?.dialog.close()
      if (change || code === "dsh/disconnected" || code === "plugins/changed") {
        clearTimeout(timer)
        queued = false
        stop?.()
        stop = undefined
        items = undefined
        list.replaceChildren()
      } else filter()
    } finally {
      busy = list.inert = false
      if (pending) pending.confirm.disabled = false
      if (queued && !closed) {
        queued = false
        void run()
      }
    }
  }

  void run()
  return {
    filter,
    refresh: () => run(),
    close() {
      closed = true
      clearTimeout(timer)
      pending?.dialog.close()
      stop?.()
    },
  }
}
