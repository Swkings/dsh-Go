import {
  Blocks,
  Bug,
  CalendarDays,
  ChartColumn,
  CodeXml,
  Copy,
  ExternalLink,
  FileText,
  GraduationCap,
  Image,
  Languages,
  Mail,
  MessageCircle,
  MessagesSquare,
  PenLine,
  Plane,
  QrCode,
  RefreshCw,
  Search,
  Sparkles,
  Terminal,
  UsersRound,
  type IconNode,
} from "lucide"
import QRCode from "qrcode"
import { OpenCommunityLink } from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { locale, tr } from "../i18n"
import type { Tool } from "../shell"
import { button, el, icon, modal } from "../ui"
import { row } from "./common"
import { due, localFeed, refreshFeed, webLink, type Feed } from "./communityFeed"
import "./community.css"

type Label = { zh: string; en: string }
type Plugin = { title: Label; name: string; version: string; summary: Label; homepage?: string }
const plugins = import.meta.glob<Plugin>("../../../market/plugins/*.json", { import: "default", eager: true })
const catalog = new Map(Object.values(plugins).map(p => [p.name, p]))
const promptIcons = new Map<string, IconNode>([
  ["doc", FileText],
  ["code", CodeXml],
  ["bug", Bug],
  ["chart", ChartColumn],
  ["school", GraduationCap],
  ["travel", Plane],
  ["search", Search],
  ["image", Image],
  ["write", PenLine],
  ["translate", Languages],
  ["terminal", Terminal],
  ["mail", Mail],
  ["calendar", CalendarDays],
])

function tile(symbol: IconNode, title: string, subtitle = "") {
  const b = button("", undefined, "community-tile")
  const mark = el("span", "community-mark")
  mark.append(icon(symbol, 20))
  const text = el("span")
  text.append(el("strong", "", title))
  if (subtitle) text.append(el("small", "", subtitle))
  b.append(mark, text)
  return b
}

function copy(text: string, label = tr("复制")) {
  const b = button(label, Copy)
  b.onclick = async () => {
    try {
      await navigator.clipboard.writeText(text)
      b.textContent = tr("已复制")
    } catch {
      b.textContent = tr("无法访问剪贴板，请选中文本手动复制")
    }
  }
  return b
}

function dateLabel(input: string) {
  const date = new Date(input.length === 10 ? input + "T00:00:00" : input)
  return date.toLocaleDateString(
    locale(),
    date.getFullYear() === new Date().getFullYear()
      ? { month: "short", day: "numeric" }
      : { month: "short", year: "numeric" },
  )
}

export const community: Tool = {
  id: "community",
  get label() {
    return tr("社区")
  },
  get group() {
    return tr("个性化")
  },
  icon: UsersRound,
  mount(root, ctx) {
    const controller = new AbortController()
    let current = localFeed()
    let dialog: HTMLDialogElement | undefined
    const status = el("span", "muted")
    status.setAttribute("role", "status")
    const refresh = button(tr("刷新"), RefreshCw)
    const body = el("div", "community-body")
    root.append(row(el("h2", "", tr("社区")), status, refresh), body)

    function popup(title: string) {
      dialog?.close()
      dialog = modal(title)
      dialog.className = "community-dialog"
      return dialog
    }

    function link(url: string, label?: string) {
      const b = button(label || tr("打开 {0}", new URL(url).hostname), ExternalLink)
      b.onclick = async () => {
        try {
          await OpenCommunityLink(url)
        } catch {
          ctx.notify(tr("无法打开该链接。"))
        }
      }
      return b
    }

    function prompt(item: Feed["prompts"][number]) {
      const d = popup(item.title)
      const actions = row(copy(item.prompt))
      if (ctx.connected) {
        const use = button(tr("填入新对话"), MessageCircle, "primary")
        use.onclick = () => {
          d.close()
          ctx.usePrompt(item.prompt)
        }
        actions.append(use)
      }
      d.append(
        el("pre", "", item.prompt),
        el("p", "", ctx.connected ? tr("提示词会加入草稿，由你确认后发送。") : tr("连接主机后可填入新对话。")),
        actions,
      )
      d.showModal()
    }

    function group(item: Feed["groups"][number]) {
      const d = popup(item.title)
      const qr = item.qr ?? item.url
      if (qr) {
        const canvas = el("canvas")
        canvas.setAttribute("role", "img")
        canvas.setAttribute("aria-label", tr("{0}的二维码", item.title))
        d.append(canvas, el("small", "", qr))
        void QRCode.toCanvas(canvas, qr, { width: 480, margin: 4 }).then(
          () => canvas.removeAttribute("style"),
          () => canvas.remove(),
        )
      }
      if (item.subtitle) d.append(el("p", "", item.subtitle))
      const actions = row()
      if (item.copy) {
        d.append(el("code", "", item.copy))
        actions.append(copy(item.copy, item.kind === "qq" ? tr("复制群号") : tr("复制")))
      }
      if (item.url) actions.append(link(item.url))
      d.append(actions)
      d.showModal()
    }

    function section(title: string, items: HTMLElement[], grid = true) {
      if (!items.length) return
      const list = el("div", grid ? "community-grid" : "community-updates")
      list.append(...items)
      const box = el("section")
      box.append(el("h3", "", title), list)
      body.append(box)
    }

    function render(feed: Feed) {
      const project = link("https://github.com/ccch1mneyyy/dsh-go", "GitHub")
      const forum = button(tr("社区论坛"), MessagesSquare, "primary")
      forum.onclick = () => ctx.open("forum")
      const intro = row(el("span", "brand-tile"), el("strong", "", "DSH Go"), project, forum)
      if (feed.tagline) intro.insertBefore(el("span", "muted", feed.tagline), project)
      intro.classList.add("community-project")
      body.replaceChildren(intro)

      section(
        tr("提示词灵感"),
        feed.prompts.map(item => {
          const b = tile(promptIcons.get(item.icon ?? "") ?? Sparkles, item.title, item.summary)
          b.onclick = () => prompt(item)
          return b
        }),
      )

      const language = locale() === "zh" ? "zh" : "en"
      const picks: HTMLButtonElement[] = []
      for (const pick of feed.plugins) {
        const plugin = catalog.get(pick.name)
        if (!plugin) continue
        const title = plugin.title[language] || plugin.name
        const description = plugin.summary[language]
        const b = tile(Blocks, title, language === "zh" ? pick.note || description : description || pick.note)
        b.onclick = () => {
          const d = popup(title)
          const url =
            webLink(plugin.homepage) ??
            "https://www.npmjs.com/package/" + plugin.name + "/v/" + encodeURIComponent(plugin.version)
          d.append(
            el("code", "", plugin.name + " · " + plugin.version),
            el("p", "", description),
            row(copy(plugin.name, tr("复制包名")), link(url)),
          )
          d.showModal()
        }
        picks.push(b)
      }
      section(tr("推荐插件"), picks)
      section(
        tr("交流与反馈"),
        feed.groups.map(item => {
          const b = tile(QrCode, item.title, item.subtitle)
          b.onclick = () => group(item)
          return b
        }),
      )
      const updates = [...feed.updates].sort((a, b) => Date.parse(b.date) - Date.parse(a.date))
      section(
        tr("更新动态"),
        updates.slice(0, 8).map(item => {
          const entry = el("article")
          const date = el("time", "", dateLabel(item.date))
          date.dateTime = item.date
          const info = el("div")
          info.append(el("strong", "", item.title))
          if (item.summary) info.append(el("p", "muted", item.summary))
          entry.append(date, info)
          if (item.url) entry.append(link(item.url))
          return entry
        }),
        false,
      )
    }

    function origin() {
      return current.origin === "bundled"
        ? tr("应用内置")
        : current.origin === "cached"
          ? tr("本地缓存")
          : tr("在线内容")
    }

    async function update() {
      refresh.disabled = true
      status.textContent = tr("正在加载…")
      const result = await refreshFeed(current, controller.signal)
      if (controller.signal.aborted) return
      refresh.disabled = false
      if (!result) {
        status.textContent = origin() + " · " + tr("社区内容暂时无法刷新，已保留当前内容。")
        return
      }
      if (result.state.feed !== current.feed) render(result.state.feed)
      current = result.state
      status.textContent = result.saved ? origin() : tr("已刷新，本机未能保存缓存。")
    }

    render(current.feed)
    status.textContent = origin()
    refresh.onclick = update
    if (due(current)) void update()
    return () => {
      controller.abort()
      dialog?.close()
    }
  },
}
