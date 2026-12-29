import { ChevronRight, FileText, Folder, MessagesSquare, X } from "lucide"
import { References as lookup } from "../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { tr } from "./i18n"
import { button, el, iconButton, setIconTitle } from "./ui"
import { fileChoice, insert, queryAt, sessionChoice, type Choice, type Query } from "./referencesSyntax"
import "./references.css"

let serial = 0

function same(a?: Query, b?: Query) {
  return a?.start === b?.start && a?.text === b?.text && a?.quoted === b?.quoted
}

export class References {
  readonly root = el("div", "references")
  private list = el("div", "references-list")
  private status = el("div", "references-status")
  private hint = el("small")
  private hide = iconButton("", X)
  private message: HTMLTextAreaElement
  private id = ""
  private scope = ""
  private query?: Query
  private dismissedAt?: number
  private composing = false
  private timer?: number
  private requests = new Set<ReturnType<typeof lookup>>()
  private recent: string[] = []
  private options: { item: Choice; element: HTMLButtonElement }[] = []
  private selected = -1

  constructor(message: HTMLTextAreaElement) {
    this.message = message
    this.root.hidden = true
    const panel = el("div", "references-panel")
    const header = el("div", "references-head")
    this.hide.tabIndex = -1
    this.hide.onclick = () => this.dismiss()
    header.append(this.hint, this.hide)
    this.status.setAttribute("role", "status")
    this.list.id = "references-" + ++serial
    this.list.setAttribute("role", "listbox")
    panel.append(header, this.status, this.list)
    this.root.append(panel)
    this.root.onmousedown = event => event.preventDefault()
    message.addEventListener("input", event => {
      if (!(event as InputEvent).isComposing) this.update()
    })
    // A programmatic selection can emit a deferred event after a different
    // chat has been bound. It must never start a lookup on that new host.
    const moved = () => {
      if (this.query || this.dismissedAt !== undefined) this.update()
    }
    message.addEventListener("selectionchange", moved)
    message.addEventListener("select", moved)
    message.addEventListener("keyup", event => {
      if (["ArrowLeft", "ArrowRight", "Home", "End"].includes(event.key)) this.update()
    })
    message.addEventListener("click", this.update)
    message.addEventListener("compositionstart", () => {
      this.close()
      this.composing = true
    })
    message.addEventListener("compositionend", () => {
      if (!this.composing) return
      this.composing = false
      this.update()
    })
    message.addEventListener("blur", () => this.close())
  }

  bind(id: string, scope: string) {
    if (this.id === id && this.scope === scope) return
    this.close()
    this.recent = []
    this.id = id
    this.scope = scope
    const input = this.message
    if (id && scope) {
      input.setAttribute("aria-autocomplete", "list")
      input.setAttribute("aria-controls", this.list.id)
      // Clicking Send selects the marked row. Do not close the picker on
      // mousedown just before the form's submit event reaches the composer.
      input.form?.addEventListener("mousedown", this.keepFocus)
    } else {
      input.removeAttribute("aria-autocomplete")
      input.removeAttribute("aria-controls")
      input.form?.removeEventListener("mousedown", this.keepFocus)
    }
  }

  private keepFocus = (event: MouseEvent) => {
    if (this.query?.text && this.selected >= 0 && (event.target as Element).closest('button[type="submit"]'))
      event.preventDefault()
  }

  close() {
    clearTimeout(this.timer)
    this.composing = false
    this.query = undefined
    this.dismissedAt = undefined
    for (const request of this.requests) void request.cancel()
    this.requests.clear()
    this.options = []
    this.selected = -1
    this.message.removeAttribute("aria-activedescendant")
    this.root.hidden = true
    this.list.replaceChildren()
    this.status.textContent = ""
  }

  private dismiss() {
    const start = this.query?.start
    this.close()
    this.dismissedAt = start
  }

  private update = () => {
    if (!this.id || !this.scope || this.composing || document.activeElement !== this.message) return
    if (this.message.closest(".draft-editor")) return
    const next = queryAt(this.message)
    if (!next && !this.query) {
      this.dismissedAt = undefined
      return
    }
    if (next && (next.start === this.dismissedAt || same(next, this.query))) return
    const typing = next && next.start === this.query?.start
    this.close()
    if (!next) return
    this.query = next
    this.root.hidden = false
    if (!typing) {
      this.list.setAttribute("aria-label", tr("插入引用"))
      this.hint.textContent = tr("↑ ↓ 选择，Enter 插入，Tab 进入目录")
      setIconTitle(this.hide, tr("关闭"))
    }
    this.status.textContent = tr("正在加载…")
    if (typing) this.timer = window.setTimeout(() => this.load(next), 120)
    else void this.load(next)
  }

  private async load(query: Query) {
    if (this.query !== query) return
    const fetch = async (kind: "file" | "session") => {
      const request = lookup(this.id, this.scope, kind, query.text)
      this.requests.add(request)
      try {
        const rows = await request
        return (rows ?? [])
          .map(row => (kind === "file" ? fileChoice(row, query.quoted) : sessionChoice(row)))
          .filter((item): item is Choice => item !== undefined)
      } catch {
        return null
      } finally {
        this.requests.delete(request)
      }
    }
    const paths = query.quoted || query.text.includes("/")
    const [files, chats] = await Promise.all([fetch("file"), paths ? [] : fetch("session")])
    if (this.query !== query || !same(query, queryAt(this.message))) return
    const bare = !query.text && !paths
    const ranks = new Map(this.recent.map((key, index) => [key, index]))
    const rank = (item: Choice) => ranks.get(item.key) ?? ranks.size
    const compare = (a: Choice, b: Choice) => rank(a) - rank(b)
    const recent = bare
      ? [...(files ?? []), ...(chats ?? [])]
          .filter(item => ranks.has(item.key))
          .sort(compare)
          .slice(0, 3)
      : []
    const ranked = (items: Choice[] | null) => {
      return (items ?? []).filter(item => !recent.includes(item)).sort(compare)
    }
    if (bare) this.group(query, tr("最近引用"), recent)
    this.group(query, tr("工作区文件"), bare ? ranked(files).slice(0, 5) : ranked(files))
    this.group(query, tr("其他会话"), ranked(chats).slice(0, bare ? 8 : 20))
    this.list.scrollTop = 0
    if (this.options.length) {
      this.status.textContent = ""
      if (query.text) this.highlight(0)
    } else {
      this.status.textContent =
        files === null || chats === null
          ? tr("主机未返回可用的引用。")
          : paths
            ? tr("没有匹配的文件或目录。")
            : tr("没有匹配的文件、目录或会话。")
    }
  }

  private group(query: Query, label: string, items: Choice[]) {
    if (!items.length) return
    const group = el("div")
    group.setAttribute("role", "group")
    group.setAttribute("aria-label", label)
    group.append(el("small", "references-label", label))
    for (const item of items) {
      const row = el("div", "references-row")
      const glyph = item.kind === "folder" ? Folder : item.kind === "file" ? FileText : MessagesSquare
      const option = button("", glyph)
      option.tabIndex = -1
      option.id = this.list.id + "-" + this.options.length
      option.setAttribute("role", "option")
      option.setAttribute("aria-selected", "false")
      option.title = item.kind === "session" ? item.label : item.detail + item.label
      const info = el("span", "references-info")
      info.append(el("span", "truncate", item.label))
      if (item.detail) info.append(el("small", "truncate", item.detail))
      option.append(info)
      option.onclick = () => this.pick(query, item)
      this.options.push({ item, element: option })
      row.append(option)
      if (item.kind === "folder") {
        const drill = iconButton(tr("展开目录 {0}", option.title), ChevronRight)
        drill.tabIndex = -1
        drill.onclick = () => this.pick(query, item, true)
        row.append(drill)
      }
      group.append(row)
    }
    this.list.append(group)
  }

  private highlight(index: number) {
    this.options[this.selected]?.element.setAttribute("aria-selected", "false")
    this.selected = index
    const { element } = this.options[index]
    element.setAttribute("aria-selected", "true")
    this.message.setAttribute("aria-activedescendant", element.id)
    element.scrollIntoView?.({ block: "nearest" })
  }

  private pick(query: Query, item: Choice, drill = false) {
    if (this.query !== query || !same(query, queryAt(this.message))) return false
    if (!drill) this.recent = [item.key, ...this.recent.filter(key => key !== item.key)].slice(0, 12)
    this.close()
    insert(this.message, query, item.mention, drill)
    return true
  }

  pickHighlighted() {
    const choice = this.options[this.selected]
    return !!(this.query?.text && choice && this.pick(this.query, choice.item))
  }

  keydown(event: KeyboardEvent) {
    if (
      !this.query ||
      this.composing ||
      event.isComposing ||
      event.keyCode === 229 ||
      event.altKey ||
      event.ctrlKey ||
      event.metaKey ||
      event.shiftKey
    )
      return false
    if (!same(this.query, queryAt(this.message))) {
      this.close()
      return false
    }
    const count = this.options.length
    const key = event.key
    const choice = this.options[this.selected]
    if (key === "Escape") this.dismiss()
    else if (count && key === "ArrowDown") this.highlight((this.selected + 1) % count)
    else if (count && key === "ArrowUp") this.highlight(this.selected <= 0 ? count - 1 : this.selected - 1)
    else if (choice && (key === "Enter" || key === "Tab")) {
      if (!event.repeat) this.pick(this.query, choice.item, key === "Tab" && choice.item.kind === "folder")
    } else return false
    event.preventDefault()
    return true
  }
}
