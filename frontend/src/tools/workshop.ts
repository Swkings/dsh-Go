import { tr, locale } from "../i18n"
import { Check, Download, Palette, PawPrint, RefreshCw, Search, Shapes } from "lucide"
import { maskSecrets } from "../privacy"
import type { Tool } from "../shell"
import { button, el, icon, notify } from "../ui"
import { field, row } from "./common"
import { type Detail, type Entry, explain, raster, targetOf, titleOf, workshopCall } from "./workshopModel"
import { showDetails } from "./workshopDetails"
import { setPet, watchPetActivity } from "./workshopPet"
import { applyTheme, themeSample } from "./workshopTheme"
import { openSubmissions } from "./workshopAuthor"
import "./workshop.css"

interface Listing {
  entries: Entry[] | null
  origin: string
  stale?: boolean
  generatedAt?: string
  canFiles?: boolean
}

let revision = 0
let openLibrary: () => void
let managingPet = false

async function appearance() {
  const current = ++revision
  const state = await workshopCall<{ theme?: Detail; pet?: Detail }>("appearance")
  if (current !== revision) return
  applyTheme(state.theme)
  setPet(state.pet, openLibrary)
}

export async function startWorkshop(open: (id: string) => void) {
  openLibrary = () => {
    managingPet = true
    open("workshop")
  }
  watchPetActivity()
  try {
    await appearance()
  } catch (e) {
    notify(tr("未能载入本机外观。 {0}", explain(e)))
  }
}

const categories: Record<string, string> = {
  ai: "AI",
  get game() {
    return tr("游戏")
  },
  get animal() {
    return tr("动物")
  },
  get anime() {
    return tr("动漫")
  },
  get original() {
    return tr("原创")
  },
  get other() {
    return tr("其他")
  },
  get minimal() {
    return tr("极简")
  },
  get glass() {
    return tr("玻璃")
  },
  get retro() {
    return tr("复古")
  },
  get fandom() {
    return tr("同人")
  },
}

function select(label: string, options: Record<string, string>) {
  const input = el("select")
  input.setAttribute("aria-label", label)
  for (const [value, text] of Object.entries(options)) input.add(new Option(text, value))
  return input
}

const key = (e: Entry) => `${e.kind}/${e.id}`

export const workshop: Tool = {
  id: "workshop",
  get label() {
    return tr("创意工坊")
  },
  icon: Shapes,
  get group() {
    return tr("个性化")
  },
  mount(root, ctx) {
    root.classList.add("workshop")
    const heading = el("h2", "", tr("创意工坊"))
    const local = button(tr("已安装"))
    const remote = button(tr("发现"))
    const picker = button(tr("导入 ZIP"), Download)
    const refresh = button(tr("刷新"), RefreshCw)
    const mine = button(tr("我的投稿"))
    const tabs = row(local, remote)
    tabs.classList.add("ws-tabs")
    const search = field(tr("搜索作品、作者或标签"), "search")
    const searchBox = el("label", "ws-search")
    searchBox.append(icon(Search), search)
    const kind = select(tr("类型"), { "": tr("全部类型"), theme: tr("主题"), pet: tr("桌宠") })
    if (managingPet) kind.value = "pet"
    managingPet = false
    const category = select(tr("分类"), { "": tr("全部分类") })
    const sort = select(tr("排序"), {
      default: tr("默认顺序"),
      title: tr("名称排序"),
      recent: tr("最近更新"),
    })
    const origin = el("p", "muted")
    const status = el("p", "muted")
    status.setAttribute("role", "status")
    const problem = el("p", "problem")
    problem.setAttribute("role", "alert")
    const gallery = el("div", "ws-gallery")
    const more = button(tr("显示更多"))
    picker.hidden = more.hidden = true
    root.append(
      row(heading, mine, picker, refresh),
      tabs,
      origin,
      row(searchBox, kind, category, sort),
      status,
      problem,
      gallery,
      more,
    )

    let market = false
    let library: Listing | undefined
    let catalog: Listing | undefined
    let limit = 24
    const page = new AbortController()
    let pending: AbortController | undefined
    let previews: AbortController | undefined
    let installed = new Map<string, Entry>()
    const covers = new Map<string, HTMLElement>()

    function readLibrary(value: Listing) {
      library = value
      installed = new Map((value.entries || []).map(e => [key(e), e]))
    }

    async function changed(message: string) {
      // A committed change also updates the app if navigation closed this tool.
      let warning = ""
      try {
        await appearance()
      } catch (e) {
        warning = tr("外观未能重新载入。 {0}", explain(e))
      }
      if (page.signal.aborted) {
        ctx.notify(message + warning)
        return
      }
      try {
        const result = await workshopCall<Listing>("library", {}, page.signal)
        if (page.signal.aborted) return
        readLibrary(result)
        market = false
        search.value = kind.value = category.value = ""
        render()
        problem.textContent = warning
        ctx.notify(message)
      } catch (e) {
        if (!page.signal.aborted) problem.textContent = tr("{0} 本机列表未能刷新。 {1}", message, explain(e))
      }
    }

    function show(item: Entry, imported?: Detail) {
      const current = installed.get(key(item))
      showDetails({
        item: market && catalog?.stale ? { ...item, unavailable: "workshop_stale" } : item,
        current,
        imported,
        local: !market && !imported,
        canFiles: !!library?.canFiles,
        lifetime: page.signal,
        changed,
        searchTag(tag) {
          search.value = tag
          render()
        },
      })
    }

    function tile(item: Entry, queue: (() => Promise<void>)[]) {
      const current = installed.get(key(item))
      const same = current?.sha256 === item.sha256
      const card = button("", undefined, "ws-tile")
      const cover = el("span", "ws-cover")
      cover.classList.add(item.kind === "theme" ? "ws-paper" : "ws-water")
      cover.append(icon(item.kind === "theme" ? Palette : PawPrint, 32))
      const title = el("strong", "truncate", maskSecrets(titleOf(item)))
      const subtitle = el(
        "span",
        "truncate",
        maskSecrets(item.author || (item.builtin ? tr("应用内置") : item.id)),
      )
      const label = el("span", "ws-caption")
      label.append(title, subtitle)
      const type = item.kind === "theme" ? tr("主题") : tr("桌宠")
      const tag = el("span", "ws-badge", type)
      if (same && current?.active) {
        tag.textContent = tr("使用中")
        tag.prepend(icon(Check, 14))
        tag.classList.add("active")
      } else if (market && current) tag.textContent = same ? tr("已安装") : item.unavailable ? type : tr("有更新")
      card.append(cover, label, tag)
      card.setAttribute(
        "aria-label",
        tag.textContent === type
          ? `${title.textContent} · ${type}`
          : `${title.textContent} · ${type} · ${tag.textContent}`,
      )
      card.onclick = () => show(item)
      const id = `${market}/${key(item)}/${item.sha256}`
      const cached = covers.get(id)
      if (cached) cover.replaceChildren(cached.cloneNode(true))
      else if (!market || (item.preview && !catalog?.stale)) {
        const local = !market
        const signal = previews!.signal
        queue.push(async () => {
          let art: HTMLElement
          if (local && item.kind === "theme") {
            const data = await workshopCall<Detail>("detail", { ...targetOf(item), local: true }, signal)
            art = themeSample(data, document.documentElement.dataset.theme === "dark")
          } else {
            const data = await workshopCall<{ image: string }>("preview", { ...targetOf(item), local }, signal)
            const url = raster(data.image)
            if (!url) return
            const img = el("img")
            img.src = url
            img.alt = ""
            art = img
          }
          if (signal.aborted) return
          art.setAttribute("aria-hidden", "true")
          covers.set(id, art)
          cover.replaceChildren(art)
        })
      }
      return card
    }

    function render(expand = false) {
      previews?.abort()
      const request = (previews = new AbortController())
      const listing = market ? catalog : library
      local.setAttribute("aria-pressed", String(!market))
      remote.setAttribute("aria-pressed", String(market))
      picker.hidden = market || !library?.canFiles
      origin.textContent = market
        ? tr("公开目录 · {0} · 搜索在本机进行。", listing?.origin || library?.origin || "")
        : tr("进入「发现」可在线浏览社区作品。")
      const items = listing?.entries ?? []
      const filtered = items.filter(e => !kind.value || e.kind === kind.value)
      const groups = new Set(filtered.map(e => e.category).filter(Boolean))
      const previous = category.value
      category.replaceChildren(new Option(tr("全部分类"), ""))
      for (const group of groups) if (group) category.add(new Option(categories[group] || group, group))
      if (groups.has(previous)) category.value = previous
      category.hidden = category.length === 1
      const terms = search.value.toLowerCase().trim().split(/\s+/)
      const matches = filtered.filter(e => {
        if (category.value && e.category !== category.value) return false
        const content = [e.id, e.title.zh, e.title.en, e.author, e.description, ...(e.tags || [])]
          .join(" ")
          .toLowerCase()
        return terms.every(word => content.includes(word))
      })
      if (sort.value === "title") matches.sort((a, b) => titleOf(a).localeCompare(titleOf(b), locale()))
      if (sort.value === "recent")
        matches.sort((a, b) =>
          (b.updatedAt || b.publishedAt || "").localeCompare(a.updatedAt || a.publishedAt || ""),
        )
      if (!expand) limit = 24
      const queue: (() => Promise<void>)[] = []
      gallery.replaceChildren(...matches.slice(0, limit).map(item => tile(item, queue)))
      more.hidden = limit >= matches.length
      status.textContent = !listing
        ? ""
        : matches.length
          ? tr("{0} 件作品", matches.length)
          : items.length
            ? tr("没有匹配的作品，试试其他关键词或分类。")
            : tr("暂无作品。")
      if (listing?.stale)
        status.textContent += tr(
          " · 暂时无法刷新，正显示 {0} 的缓存。",
          new Date(listing.generatedAt!).toLocaleDateString(locale()),
        )
      const load = async () => {
        while (queue.length && !request.signal.aborted) {
          try {
            await queue.shift()!()
          } catch {
            // A missing thumbnail does not block detail and package verification.
          }
        }
      }
      for (let i = 0; i < 3; i++) void load()
    }

    async function refreshList(browse: boolean) {
      pending?.abort()
      const request = (pending = new AbortController())
      market = browse
      problem.textContent = ""
      render()
      status.textContent = tr("正在加载…")
      refresh.disabled = true
      try {
        const list = await workshopCall<Listing>(browse ? "list" : "library", {}, request.signal)
        if (request.signal.aborted) return
        if (browse) catalog = list
        else readLibrary(list)
        covers.clear()
        render()
      } catch (e) {
        if (request.signal.aborted) return
        render()
        problem.textContent = explain(e)
      } finally {
        if (request === pending) refresh.disabled = false
      }
    }

    picker.onclick = async () => {
      picker.disabled = true
      problem.textContent = ""
      try {
        const data = await workshopCall<Detail & { cancelled?: boolean }>("import")
        if (data.cancelled) return
        if (page.signal.aborted) {
          await workshopCall("discard", { importId: data.importId })
          return
        }
        show(data.entry, data)
      } catch (e) {
        if (!page.signal.aborted) problem.textContent = explain(e)
      } finally {
        picker.disabled = false
      }
    }
    mine.onclick = () => openSubmissions(library?.entries || [], categories, page.signal)
    local.onclick = () => refreshList(false)
    remote.onclick = () => refreshList(true)
    refresh.onclick = () => refreshList(market)
    search.oninput = () => render()
    kind.onchange = category.onchange = sort.onchange = () => render()
    more.onclick = () => {
      limit += 24
      render(true)
    }
    void refreshList(false)
    return () => {
      page.abort()
      pending?.abort()
      previews?.abort()
    }
  },
}
