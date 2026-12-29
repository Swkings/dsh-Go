import { Store, Sparkles } from "lucide"
import { ReadHostPlugins } from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { api } from "../api"
import { locale, tr } from "../i18n"
import { maskSecrets } from "../privacy"
import type { Tool, ToolContext } from "../shell"
import { button, el } from "../ui"
import { field, row } from "./common"
import { askPluginGuide } from "./guide"
import { archiveCheck } from "./pluginArchive"
import { catalog, categories, label, matches, tags, withdrawn } from "./pluginCatalog"
import { enterMarket, features, hostStatus, marketDetails, type Inventory } from "./pluginMarketDetails"

function browse(root: HTMLElement, ctx: ToolContext) {
  let closed = false
  let dialog: HTMLDialogElement | undefined
  let inventory: Inventory | undefined
  const heading = row(el("h2", "", tr("插件市场")), el("small", "muted", tr("应用内置")))
  const archive = archiveCheck()
  const search = field(tr("搜索插件"), "search")
  const clear = button(tr("清除筛选"))
  const scope = el("select")
  scope.setAttribute("aria-label", tr("插件来源"))
  scope.add(new Option(tr("全部"), ""))
  scope.add(new Option(tr("官方"), "official"))
  const category = el("select")
  category.setAttribute("aria-label", tr("分类"))
  const chosen = new Set<string>()
  const filters = el("details", "market-filters")
  const summary = el("summary")
  const chips = row()
  filters.append(summary, chips)
  const stats = el("p", "muted")
  stats.setAttribute("role", "status")
  const grid = el("div", "tool-grid")
  const host = el("div")
  host.setAttribute("role", "status")
  const sorted = [...catalog.values()].sort((a, b) => label(a.title).localeCompare(label(b.title), locale()))

  function render() {
    const scoped = scope.value ? sorted.filter(entry => entry.official) : sorted
    const group = scoped.filter(entry => !category.value || entry.category === category.value)
    for (const option of category.options)
      option.hidden = !!option.value && !option.selected && !scoped.some(entry => entry.category === option.value)
    for (const chip of chips.querySelectorAll("button")) {
      const active = chosen.has(chip.value)
      chip.hidden = !active && !group.some(entry => entry.tags.includes(chip.value))
      chip.setAttribute("aria-pressed", String(active))
    }
    summary.textContent = [tr("标签"), ...Array.from(chosen, id => label(tags.get(id)!.title))].join(" · ")
    const rows = matches(group, search.value, chosen)
    stats.textContent = rows.length ? tr("{0} 个插件", rows.length) : tr("没有匹配的插件")
    clear.disabled = !search.value && !category.value && !scope.value && !chosen.size
    const cards = rows.map(entry => {
      const tile = button("", undefined, "tool-card market-entry")
      tile.append(
        el("strong", "", label(entry.title)),
        el("small", "muted", features(entry)),
        el("span", "", label(entry.summary)),
        el("small", "muted", entry.name + " · " + entry.version),
      )
      if (inventory?.has(entry.name)) tile.append(el("small", "", hostStatus(entry, inventory)))
      tile.onclick = () => {
        dialog = marketDetails(entry, ctx, inventory)
      }
      return tile
    })
    grid.replaceChildren(...cards)
  }
  category.add(new Option(tr("全部分类"), ""))
  for (const [id, item] of categories)
    if (sorted.some(entry => entry.category === id)) category.add(new Option(label(item.title), id))
  for (const [id, item] of tags) {
    const chip = button(label(item.title), undefined, "market-tag")
    chip.value = id
    chip.onclick = () => {
      if (!chosen.delete(id)) chosen.add(id)
      render()
    }
    chips.append(chip)
  }
  search.oninput = scope.onchange = category.onchange = render
  clear.onclick = () => {
    search.value = scope.value = category.value = ""
    chosen.clear()
    render()
    search.focus()
  }
  if (ctx.connected) {
    const check = button(tr("核对主机版本"))
    const manage = button(tr("管理插件"))
    manage.onclick = () => ctx.open("plugins")
    const ask = button(tr("问 AI"), Sparkles)
    ask.onclick = async () => {
      ask.disabled = true
      try {
        const guide = await import("./guideData")
        if (!closed && !dialog?.open) dialog = askPluginGuide(ctx, guide)
      } catch {
        if (!closed) ctx.notify(tr("无法打开离线指南。"))
      } finally {
        ask.disabled = false
      }
    }
    heading.append(check, manage, ask)
    let connection: string | undefined
    check.onclick = async () => {
      grid.inert = check.disabled = true
      inventory = undefined
      archive.compare(inventory)
      render()
      host.replaceChildren(el("p", "muted", tr("正在读取插件…")))
      try {
        const key = await api.promptConnection()
        if (closed) return
        if (connection && key !== connection) throw new Error()
        connection = key
        const { items } = await ReadHostPlugins(key, true)
        if (closed) return
        if (!items || (await api.promptConnection()) !== key) throw new Error()
        if (closed) return
        inventory = new Map()
        host.replaceChildren(el("p", "muted", tr("最近核对的主机：{0}", maskSecrets(ctx.host || tr("当前主机")))))
        for (const item of items) {
          inventory.set(item.name, inventory.has(item.name) ? null : item)
          if (item.installed && withdrawn(item.name, item.version))
            host.append(
              el(
                "p",
                "problem",
                maskSecrets(item.name + "@" + item.version) + " · " + tr("此版本已下架，建议卸载"),
              ),
            )
        }
      } catch {
        if (closed) return
        inventory = undefined
        host.replaceChildren(el("p", "problem", tr("没能读取插件")))
      } finally {
        grid.inert = check.disabled = false
        if (!closed) {
          archive.compare(inventory)
          render()
        }
      }
    }
  }
  root.replaceChildren(
    heading,
    el("p", "muted", tr("可离线浏览目录和检查插件包，不会安装插件。核对版本只读取当前主机的插件列表。")),
    archive.panel,
    row(search, scope, category, clear),
    filters,
    host,
    stats,
    grid,
  )
  render()
  return () => {
    closed = true
    dialog?.close()
  }
}

export const pluginMarket: Tool = {
  id: "plugin-market",
  get label() {
    return tr("插件市场")
  },
  get group() {
    return tr("配置")
  },
  icon: Store,
  mount(root, ctx) {
    const start = button(tr("进入插件市场"))
    root.append(row(el("h2", "", tr("插件市场")), start))
    let dialog: HTMLDialogElement | undefined
    let dispose: (() => void) | undefined
    start.onclick = () => {
      dialog = enterMarket(() => {
        dispose = browse(root, ctx)
      })
    }
    start.click()
    return () => {
      dialog?.close()
      dispose?.()
    }
  },
}
