import { tr } from "../i18n"
import { Blocks, BookOpen } from "lucide"
import { mountSkills } from "./skills"
import { mountAgentPresets } from "./agentPresets"
import type { Tool } from "../shell"
import { el } from "../ui"
import { action, field, row } from "./common"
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
    const stopSkills = mountSkills(root, ctx)
    const stopPresets = mountAgentPresets(root, ctx.host ?? "", ctx)
    return () => {
      stopSkills()
      stopPresets()
    }
  },
}
