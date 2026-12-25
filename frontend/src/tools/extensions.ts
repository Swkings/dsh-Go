import { tr } from "../i18n"
import { Blocks, BookOpen, Cable } from "lucide"
import { rpc, subscribe } from "../api"
import type { Tool } from "../shell"
import { el, errorText, modal, notify } from "../ui"
import { action, card, confirmAction, field, row, sessionSelect } from "./common"

interface Plugin {
  entryId: string
  moduleName: string
  enabled: boolean
  fiberPhase?: string
  readOnlyReason?: string
}
interface Bundle {
  name: string
  enabled: boolean
  installed: boolean
  optional?: boolean
  version?: string
  description?: string
  readOnlyReason?: string
}
interface Receipt {
  application: string
  error?: { code: string }
  restartReason?: string
}

export const plugins: Tool = {
  id: "plugins",
  get label() {
    return tr("插件")
  },
  get group() {
    return tr("配置")
  },
  icon: Blocks,
  requiresConnection: true,
  mount(root) {
    const search = field(tr("搜索名称"))
    const list = el("div", "tool-list")
    const type = el("select")
    type.setAttribute("aria-label", tr("插件类型"))
    type.add(new Option(tr("插件包"), "bundle"))
    type.add(new Option(tr("加载项"), "plugin"))
    root.append(row(type, search, action(tr("刷新"), load)), list)
    let rows: (Bundle | Plugin)[] = []
    let generation = 0
    async function load() {
      const current = ++generation
      rows = []
      list.replaceChildren(el("p", "muted", tr("正在读取插件…")))
      try {
        const result = await rpc(
          type.value === "bundle" ? "pluginManager/listBundles" : "pluginManager/listPlugins",
        )
        if (current !== generation) return
        rows = result
        render()
      } catch (e) {
        if (current === generation) list.replaceChildren(el("p", "problem", errorText(e)))
      }
    }
    function render() {
      list.replaceChildren()
      const query = search.value.trim().toLowerCase()
      for (const plugin of rows) {
        const bundle = "name" in plugin
        const name = bundle ? plugin.name : plugin.moduleName
        if (!name.toLowerCase().includes(query)) continue
        const desc = bundle ? [plugin.version, plugin.description] : [plugin.entryId, plugin.fiberPhase]
        const item = card(name, desc.filter(Boolean).join(" · "))
        const actions = row(el("span", "muted", plugin.enabled ? tr("已启用") : tr("未启用")))
        if (plugin.readOnlyReason) actions.append(el("span", "muted", plugin.readOnlyReason))
        else if (bundle && !plugin.installed && !plugin.optional && !plugin.enabled)
          actions.append(el("span", "muted", tr("尚未安装")))
        else {
          const enabled = !plugin.enabled
          const verb = enabled ? tr("启用") : tr("停用")
          actions.append(
            action(verb, () =>
              confirmAction(verb + " " + name + "？", tr("将修改当前主机的插件配置。"), async () => {
                const receipt = bundle
                  ? await rpc<Receipt>("pluginManager/setBundleEnabled", { name, enabled })
                  : await rpc<Receipt>("pluginManager/setPluginEnabled", { id: plugin.entryId, enabled })
                if (receipt.application === "restart-required") notify(tr("主机需要重启才能生效"))
                else if (receipt.application !== "applied")
                  throw new Error(receipt.error?.code || receipt.application)
                await load()
              }),
            ),
          )
        }
        item.append(actions)
        list.append(item)
      }
      if (!list.childElementCount) list.append(el("p", "muted", tr("没有匹配的插件")))
    }
    type.onchange = load
    search.oninput = render
    void load()
  },
}

interface Server {
  name: string
  configured: boolean
  status: { state: string; toolCount?: number; reason?: string }
}
interface Probe {
  ok: boolean
  stage?: string
  durationMs: number
  toolNames: string[]
  closeConfirmed: boolean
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
  mount(root) {
    const list = el("div", "tool-list")
    let stop: (() => void) | undefined
    function watch() {
      stop?.()
      list.replaceChildren(el("p", "muted", tr("正在同步…")))
      stop = subscribe<Server[]>(
        "mcpManager/watch",
        {},
        servers => {
          list.replaceChildren()
          for (const { name, status, configured } of servers) {
            const item = card(
              name,
              [status.state, status.reason, status.toolCount == null ? "" : tr("{0} 个工具", status.toolCount)]
                .filter(Boolean)
                .join(" · "),
            )
            if (configured) {
              const probe = action(tr("测试连接"), async () => {
                const result = await rpc<Probe>("mcpManager/probe", { name })
                const d = modal(result.ok ? tr("连接成功") : tr("连接失败"))
                d.append(el("p", "", tr("耗时 {0} ms · {1}", Math.round(result.durationMs), result.stage || name)))
                if (result.toolNames?.length) d.append(el("pre", "", result.toolNames.join("\n")))
                if (!result.closeConfirmed) d.append(el("p", "problem", tr("主机未确认测试连接已释放")))
                d.showModal()
              })
              item.append(
                row(
                  probe,
                  action(tr("重启"), () =>
                    confirmAction(tr("重启 MCP 服务？"), name, () => rpc("mcpManager/restart", { name })),
                  ),
                ),
              )
            }
            list.append(item)
          }
          if (!servers.length) list.append(el("p", "muted", tr("当前主机没有 MCP 服务")))
        },
        message => list.replaceChildren(el("p", "problem", message)),
      )
    }
    root.append(row(el("h2", "", tr("MCP 服务")), action(tr("刷新"), watch)), list)
    watch()
    return () => stop?.()
  },
}

export const skills: Tool = {
  id: "skills",
  get label() {
    return tr("技能与预设")
  },
  get group() {
    return tr("配置")
  },
  icon: BookOpen,
  requiresConnection: true,
  mount(root) {
    const header = row(el("h2", "", tr("会话技能")))
    const list = el("div", "tool-grid")
    const presets = el("div", "tool-grid")
    root.append(header, list, el("h2", "", tr("Agent 预设")), presets)
    let generation = 0
    void sessionSelect(async sessionId => {
      const current = ++generation
      list.replaceChildren()
      if (!sessionId) return
      try {
        const { skills } = await rpc("skills/list", { request: { sessionId } })
        if (current !== generation) return
        for (const skill of skills) {
          const item = card("/" + skill.name, skill.description)
          if (skill.whenToUse) item.append(el("p", "", skill.whenToUse))
          if (skill.path) item.append(el("code", "", skill.path))
          list.append(item)
        }
        if (!skills.length) list.append(el("p", "muted", tr("此会话没有可用技能")))
      } catch (e) {
        if (current === generation) list.append(el("p", "problem", errorText(e)))
      }
    })
      .then(select => header.append(select))
      .catch(e => notify(errorText(e)))
    void rpc("agentPresets/list")
      .then(data => {
        for (const preset of data.presets) {
          const item = card(
            (preset.name || preset.id) + (preset.isDefault ? tr(" · 默认") : ""),
            preset.description,
          )
          if (preset.broken) item.append(el("p", "problem", preset.broken))
          else
            item.append(
              action(tr("查看预设"), async () => {
                const doc = await rpc("agentPresets/read", { agentPreset: preset.id })
                const d = modal(preset.name || preset.id)
                d.append(el("pre", "", doc.content))
                d.showModal()
              }),
            )
          presets.append(item)
        }
      })
      .catch(e => presets.append(el("p", "problem", errorText(e))))
  },
}
