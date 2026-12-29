import { ArrowLeft, ArrowRight, BookOpen, List, Search, Sparkles, X } from "lucide"
import { languages, locale, tr } from "../i18n"
import type { Tool, ToolContext } from "../shell"
import { button, el, icon, iconButton, markdown, modal } from "../ui"
import type { Section } from "./guideData"
import "./guide.css"

type Reader = typeof import("./guideData")

function questions(section: Section, harmony: boolean) {
  const { page, title, chapter } = section
  const intro = title === chapter
  if (page === "10-settings.md") {
    if (intro) return [tr("DSH Go 能做什么？我该从哪里开始？")]
    if (title === "权限" || title === "Permissions") {
      if (harmony) return [tr("「完全权限」打开后会怎样？有什么风险？")]
      return [
        tr("「完全权限」打开后会怎样？有什么风险？"),
        tr("「访问手机文件」打开后，AI 能读写哪些文件？怎么关掉？"),
      ]
    }
  }
  if (page === "04-phone-control.md" && !harmony) {
    if (intro) return [tr("手机操控是怎么工作的？有什么风险？")]
    if (title === "始终允许" || title === "Always allow")
      return [tr("手机操控选「始终免确认」会怎样？和「每次都询问」比风险在哪？")]
    if (title === "应用名单" || title === "App rules")
      return [tr("手机操控的应用名单有什么用？放开银行、支付类 App 有什么风险？")]
  }
  if (page === "01-chat.md" && (title === "回答提问、处理授权" || title === "Answer questions and approvals"))
    return [tr("「本对话都允许」会放行哪些操作？怎么关掉？")]
  if (page === "08-plugins.md" && intro) return [tr("插件能做什么？装第三方插件要注意什么？")]
  if (page === "03-engine-hosts.md" && intro) return [tr("怎么连接自己的电脑或服务器？和用本机有什么不同？")]
  return [tr("请解释「{0}」的用法和注意事项。", title)]
}

function ask(ctx: ToolContext, section: Section, harmony: boolean, edition: string) {
  const dialog = modal(tr("结合本节提问"))
  dialog.className = "guide-question"
  const input = el("textarea")
  const suggestions = questions(section, harmony)
  input.rows = 4
  input.autocomplete = "off"
  input.value = suggestions[0]
  input.setAttribute("aria-label", tr("结合本节提问"))
  const add = button(tr("加入草稿"), Sparkles, "primary")
  input.oninput = () => {
    add.disabled = !input.value.trim()
  }
  const topic = section.chapter === section.title ? section.chapter : section.chapter + " › " + section.title
  const source = section.source.replace(/\[([^\]]+)\]\([^)]+\.md(?:#[^)]*)?\)/g, "$1")
  const preview = el("details")
  preview.append(el("summary", "", topic), el("pre", "", source))
  const cancel = button(tr("取消"))
  cancel.onclick = () => dialog.close()
  add.onclick = () => {
    const question = input.value.trim()
    if (!dialog.open || !question) return
    dialog.close()
    ctx.usePrompt(
      [tr("请根据下面的 DSH Go 指南回答问题。"), question, edition + " · " + topic, source].join("\n\n"),
    )
  }
  const buttons = el("div", "actions")
  buttons.append(cancel, add)
  dialog.append(el("p", "", tr("问题和本节原文会追加到新对话的草稿。现有内容会保留，由你确认后发送。")), preview)
  if (suggestions.length > 1) {
    const choose = el("div", "tool-row")
    for (const text of suggestions) {
      const suggestion = button(text)
      suggestion.onclick = () => {
        input.value = text
        add.disabled = false
        input.focus()
      }
      choose.append(suggestion)
    }
    dialog.append(choose)
  }
  dialog.append(input, buttons)
  dialog.showModal()
  input.select()
  return dialog
}

function highlight(node: HTMLElement, text: string, query: string) {
  const at = query ? text.toLowerCase().indexOf(query.toLowerCase()) : -1
  if (at < 0) node.textContent = text
  else
    node.append(
      text.slice(0, at),
      el("mark", "", text.slice(at, at + query.length)),
      text.slice(at + query.length),
    )
  return node
}

export function askPluginGuide(ctx: ToolContext, data: Reader) {
  const harmony = import.meta.env.MODE === "ohos"
  const book = data.readGuide(locale(), harmony)
  const intro = book.sections.find(
    section => section.page === "08-plugins.md" && section.title === section.chapter,
  )!
  return ask(ctx, intro, harmony, book.version + " · " + (harmony ? "HarmonyOS" : "Android / iOS"))
}

function reader(root: HTMLElement, ctx: ToolContext, data: Reader) {
  const harmony = import.meta.env.MODE === "ohos"
  let book = data.readGuide(locale(), harmony)
  const edition = book.version + " · " + (harmony ? "HarmonyOS" : "Android / iOS")
  let dialog: HTMLDialogElement | undefined
  let current = -1
  let scroll = 0

  const heading = el("div", "tool-row")
  const language = el("select")
  language.setAttribute("aria-label", tr("指南语言"))
  for (const key of ["zh", "en"] as const) language.add(new Option(languages[key], key))
  language.value = book.lang
  heading.append(el("h2", "", tr("离线指南")), el("small", "", edition), language)
  const help = el("p", "muted", tr("本指南介绍移动版，实际功能和入口因客户端、平台和主机而异。"))
  const index = el("div", "guide-index")
  const search = el("div", "guide-search")
  const input = el("input")
  input.type = "search"
  input.autocomplete = "off"
  input.placeholder = tr("搜索指南标题和正文")
  input.setAttribute("aria-label", input.placeholder)
  const clear = iconButton(tr("清除搜索"), X)
  search.append(icon(Search), input, clear)
  const count = el("small")
  count.setAttribute("role", "status")
  const cards = el("div", "guide-cards")
  index.append(search, count, cards)
  const article = el("article", "guide-article")
  root.classList.add("guide")
  root.replaceChildren(heading, help, index, article)

  function results() {
    const query = input.value.trim()
    const rows = data.search(book, query)
    clear.hidden = !input.value
    count.textContent = !query
      ? tr("指南目录")
      : rows.length
        ? tr("找到 {0} 项", rows.length)
        : tr("没有匹配的章节。")
    cards.lang = book.lang
    cards.replaceChildren()
    for (const [i, row] of rows.entries()) {
      const b = button("", undefined, "guide-card")
      if (!query) b.append(el("small", "guide-number", String(i + 1).padStart(2, "0")))
      const label = el("span")
      label.append(highlight(el("strong"), row.title, query), highlight(el("small"), row.summary, query))
      b.append(label)
      b.onclick = () => open(row.index)
      cards.append(b)
    }
  }

  function contents() {
    current = -1
    article.hidden = true
    index.hidden = false
    root.scrollTop = scroll
  }

  function open(position: number) {
    if (current < 0) scroll = root.scrollTop
    current = position
    const selected = book.sections[current]
    index.hidden = true
    article.hidden = false
    const bar = el("div", "tool-row")
    const list = button(tr("指南目录"), List)
    list.onclick = () => {
      contents()
      input.focus({ preventScroll: true })
    }
    const select = el("select")
    select.lang = book.lang
    select.setAttribute("aria-label", tr("选择章节"))
    let group: HTMLOptGroupElement | undefined
    for (const [i, s] of book.sections.entries()) {
      if (!group || book.sections[i - 1]?.page !== s.page) {
        group = el("optgroup")
        group.label = s.chapter
        select.append(group)
      }
      group.append(new Option(s.title, String(i)))
    }
    select.value = String(current)
    select.onchange = () => open(Number(select.value))
    bar.append(list, select)
    const askButton = button(tr("问 AI"), Sparkles)
    askButton.disabled = !ctx.connected
    askButton.onclick = () => {
      if (askButton.isConnected && ctx.connected && !dialog?.open) dialog = ask(ctx, selected, harmony, edition)
    }
    bar.append(askButton)
    if (!ctx.connected) bar.append(el("small", "", tr("请先连接主机。")))
    const page = el("section", "guide-copy")
    page.lang = book.lang
    const title = el("h2", "", selected.title)
    title.tabIndex = -1
    if (selected.chapter !== selected.title) page.append(el("small", "", selected.chapter))
    const body = markdown(selected.source)
    for (const link of body.querySelectorAll(".link-text")) {
      const match = link.textContent?.match(/^(.+) \(([^)]+)\)$/)
      if (!match) continue
      const [, label, href] = match
      const to = data.location(book, href)
      if (to < 0 && href !== "../README.md") continue
      const b = button(label, undefined, "guide-link")
      b.onclick = () => (to < 0 ? list.click() : open(to))
      link.replaceWith(b)
    }
    page.append(title, body)
    const nav = el("nav", "guide-nav")
    const previous = button(tr("上一节"), ArrowLeft)
    const next = button(tr("下一节"))
    next.append(icon(ArrowRight))
    previous.disabled = current === 0
    next.disabled = current === book.sections.length - 1
    previous.onclick = () => open(position - 1)
    next.onclick = () => open(position + 1)
    nav.append(previous, next)
    article.replaceChildren(bar, page, nav)
    title.focus({ preventScroll: true })
    root.scrollTop = 0
  }

  input.oninput = event => {
    if (!(event as InputEvent).isComposing) results()
  }
  input.addEventListener("compositionend", results)
  clear.onclick = () => {
    input.value = ""
    results()
    input.focus()
  }
  language.onchange = () => {
    const old = book.sections[current]
    const offset = old ? current - data.location(book, old.page) : 0
    book = data.readGuide(language.value, harmony)
    results()
    if (old) open(data.location(book, old.page) + offset)
  }
  results()
  contents()
  return () => {
    dialog?.close()
    root.replaceChildren()
  }
}

export const guide: Tool = {
  id: "guide",
  get label() {
    return tr("使用帮助")
  },
  icon: BookOpen,
  get group() {
    return tr("个性化")
  },
  mount(root, ctx) {
    const loading = el("p", "muted", tr("正在加载…"))
    root.append(loading)
    let closed = false
    let dispose: (() => void) | undefined
    void import("./guideData")
      .then(data => {
        if (!closed) dispose = reader(root, ctx, data)
      })
      .catch(() => {
        if (!closed) loading.textContent = tr("无法打开离线指南。")
      })
    return () => {
      closed = true
      dispose?.()
    }
  },
}
