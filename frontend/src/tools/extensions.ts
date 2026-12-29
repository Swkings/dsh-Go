import { tr } from "../i18n"
import { Blocks, BookOpen } from "lucide"
import { rpc } from "../api"
import { mountAgentPresets } from "./agentPresets"
import type { Tool } from "../shell"
import { el, errorText, notify } from "../ui"
import { action, card, field, row, sessionSelect } from "./common"
import { mountHostPlugins } from "./hostPlugins"
import { mountCordis } from "./cordis"
import { mountNativePanels } from "./nativePanels"

export { mcp } from "./mcp"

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
  mount(root, ctx) {
    const search = field(tr("搜索名称"))
    const list = el("div", "tool-list")
    const type = el("select")
    type.setAttribute("aria-label", tr("插件类型"))
    type.add(new Option(tr("插件包"), "bundle"))
    type.add(new Option(tr("加载项"), "plugin"))
    type.add(new Option(tr("动态插件 · Cordis"), "cordis"))
    type.add(new Option(tr("原生面板"), "panels"))
    root.append(row(type, search, action(tr("刷新"), () => section.refresh())), list)
    function mountSelection() {
      if (type.value === "cordis") return mountCordis(list, ctx, search)
      if (type.value === "panels") return mountNativePanels(list, search)
      return mountHostPlugins(list, ctx, { kind: type.value === "bundle" ? "bundle" : "plugin", search })
    }
    let section = mountSelection()
    type.onchange = () => {
      section.close()
      section = mountSelection()
    }
    search.oninput = () => section.filter()
    return () => section.close()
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
  mount(root, ctx) {
    const header = row(el("h2", "", tr("会话技能")))
    const list = el("div", "tool-grid")
    root.append(header, list)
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
    return mountAgentPresets(root, ctx.host ?? "", ctx)
  },
}
