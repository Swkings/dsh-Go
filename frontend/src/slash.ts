import { ArrowDownLeft, ChevronRight, X } from "lucide"
import { tr } from "./i18n"
import {
  appCommands,
  builtins,
  catalog,
  exact,
  matches,
  parse,
  type SlashChoice,
  type SlashRow,
} from "./slashCommands"
import { button, el, icon, iconButton, notify, setIconTitle } from "./ui"
import "./slash.css"

export type { SlashChoice, SlashRow } from "./slashCommands"

type Loader = (id: string, scope: string) => Promise<SlashRow[]> & { cancel?: () => unknown }
let serial = 0

export class SlashPicker {
  readonly root = el("div", "slash")
  private list = el("div", "slash-list")
  private status = el("div", "slash-status")
  private dismiss = iconButton("", X)
  private id = ""
  private scope = ""
  private subagent = false
  private canExport = true
  private rows?: SlashRow[]
  private previous?: SlashRow[]
  private pending?: { call: ReturnType<Loader>; done: Promise<void> }
  private failed = false
  private version = 0
  private submitting?: number
  private composing = false
  private dismissed?: string
  private selected = -1
  private moved = false
  private text = ""
  private caret = 0

  constructor(
    private input: HTMLTextAreaElement,
    private load: Loader,
    private execute: (choice: SlashChoice, line: string) => void,
    private hasAttachments: () => boolean,
  ) {
    this.root.hidden = true
    this.list.id = "slash-" + ++serial
    this.list.setAttribute("role", "listbox")
    this.status.setAttribute("role", "status")
    this.dismiss.tabIndex = -1
    this.dismiss.onclick = () => this.hideDraft()
    const panel = el("div", "slash-panel")
    panel.append(this.list, this.status, this.dismiss)
    this.root.append(panel)
    this.root.onmousedown = event => event.preventDefault()
    input.addEventListener("input", event => {
      if (!this.composing && !(event as InputEvent).isComposing) this.update()
    })
    // Programmatic selection changes after a draft switch may only update
    // an already-open menu. They never start a lookup.
    const moved = () => {
      if (!this.root.hidden && !this.sameCaret()) this.update()
    }
    input.addEventListener("select", moved)
    input.addEventListener("selectionchange", moved)
    input.addEventListener("click", moved)
    input.addEventListener("compositionstart", () => {
      this.close()
      this.composing = true
    })
    input.addEventListener("compositionend", () => {
      if (!this.composing) return
      this.composing = false
      this.update()
    })
    input.addEventListener("blur", () => this.close())
  }

  bind(id: string, scope: string, subagent = false) {
    if (id === this.id && scope === this.scope && subagent === this.subagent) return
    this.close()
    this.id = id
    this.scope = scope
    this.subagent = subagent
    this.rows = undefined
  }

  reset() {
    this.close()
    this.previous = this.rows = undefined
    this.id = this.scope = ""
    this.subagent = false
  }

  setExportAvailable(enabled: boolean) {
    if (this.canExport === enabled) return
    this.canExport = enabled
    if (!this.root.hidden) this.update()
  }

  refresh() {
    const visible = !this.root.hidden
    this.close()
    this.rows = undefined
    if (visible) this.update()
  }

  private clearRows() {
    this.selected = -1
    this.moved = false
    this.list.replaceChildren()
    this.status.textContent = ""
    if (this.input.getAttribute("aria-activedescendant")?.startsWith(this.list.id + "-"))
      this.input.removeAttribute("aria-activedescendant")
    const controls = this.input.getAttribute("aria-controls")?.split(" ")
    if (controls?.includes(this.list.id)) {
      const other = controls.filter(id => id !== this.list.id).join(" ")
      if (other) this.input.setAttribute("aria-controls", other)
      else this.input.removeAttribute("aria-controls")
    }
  }

  close() {
    this.version++
    this.input.form?.removeEventListener("mousedown", this.keepFocus)
    this.root.hidden = true
    this.clearRows()
    this.dismissed = undefined
    this.composing = false
    this.failed = false
    this.text = ""
    const pending = this.pending
    this.pending = undefined
    void pending?.call.cancel?.()
  }

  private hideDraft() {
    this.close()
    this.dismissed = this.input.value
  }

  private ensure() {
    if (!this.id || !this.scope || this.subagent || this.rows || this.failed) return
    if (!this.pending) {
      const call = this.load(this.id, this.scope)
      const done = call
        .then(
          rows => {
            if (this.pending?.call !== call) return
            this.rows = rows
            this.previous = rows.filter(row => !row.skill)
          },
          () => {
            if (this.pending?.call === call) this.failed = true
          },
        )
        .finally(() => {
          if (this.pending?.call === call) this.pending = undefined
        })
      this.pending = { call, done }
    }
    return this.pending.done
  }

  private commands() {
    if (this.subagent) return appCommands()
    return catalog(this.id ? (this.rows ?? []) : (this.previous ?? []))
  }

  private visible(items: SlashChoice[]) {
    return items.filter(
      item => item.name !== "export" || (this.canExport && this.id),
    )
  }

  // Send should await the in-flight catalog, not blur the field, cancel the
  // lookup and issue another one against a potentially different snapshot.
  private keepFocus = (event: MouseEvent) => {
    if ((event.target as Element).closest('button[type="submit"]')) event.preventDefault()
  }

  private sameCaret() {
    return (
      this.input.value === this.text &&
      this.input.selectionStart === this.caret &&
      this.input.selectionEnd === this.caret
    )
  }

  private update() {
    const input = this.input
    if (input.closest(".draft-editor")) return
    const text = input.value
    const caret = input.selectionEnd
    const query = parse(text.slice(0, caret))
    if (
      !query ||
      input.readOnly ||
      input.disabled ||
      input.selectionStart !== caret ||
      this.hasAttachments() ||
      document.activeElement !== input
    ) {
      this.close()
      return
    }
    if (this.dismissed !== undefined) {
      if (text.trim() !== "/" || this.dismissed.trim() === "/") {
        this.dismissed = text
        return
      }
      this.dismissed = undefined
    }
    const version = ++this.version
    input.form?.addEventListener("mousedown", this.keepFocus)
    this.text = text
    this.caret = caret
    const draw = () => {
      if (version !== this.version || !this.sameCaret()) return
      const picked = this.moved && this.list.children[this.selected]?.querySelector("code")?.textContent
      this.clearRows()
      const all = this.commands()
      const visible = this.visible(all)
      this.root.hidden = false
      this.list.setAttribute("aria-label", tr("指令菜单"))
      setIconTitle(this.dismiss, tr("关闭"))
      if (query.rest) {
        const choice = exact(visible, query.token)
        if (
          choice?.hint &&
          !query.rest.trim() &&
          !text.slice(caret).trim() &&
          !/[\n\r]/.test(text.slice(0, caret))
        ) {
          this.status.textContent = "/" + choice.name + " " + choice.hint + " · " + tr("输入参数后发送")
        } else this.root.hidden = true
        return
      }
      const choices = matches(visible, query.token)
      const refs = input.getAttribute("aria-controls")
      input.setAttribute("aria-controls", refs ? refs + " " + this.list.id : this.list.id)
      const full = parse(text)!
      const known = exact(all, full.token)
      const end = known ? full.leading + 1 + full.token.length : caret
      const suffix = text.slice(end)
      choices.forEach((choice, index) => {
        const insert =
          !!suffix || choice.kind === "skill" || !!choice.takesInput || (!!query.token && known !== choice)
        const intent = choice.kind === "skill" ? tr("技能 · 填入") : insert ? tr("命令 · 填入") : tr("命令 · 执行")
        const option = button("")
        option.tabIndex = -1
        option.id = this.list.id + "-" + index
        option.setAttribute("role", "option")
        option.setAttribute("aria-selected", "false")
        const body = el("span", "slash-info")
        const title = el("span", "slash-title")
        if (choice.name !== choice.label) title.append(el("strong", "truncate", choice.label))
        title.append(el("code", "truncate", "/" + choice.name))
        const detail = choice.description ? intent + " · " + choice.description : intent
        body.append(title, el("small", "truncate", detail))
        option.title = detail
        option.append(body, icon(insert ? ChevronRight : ArrowDownLeft, 16))
        option.onclick = () => {
          if (
            this.version !== version ||
            option.parentElement !== this.list ||
            !this.sameCaret() ||
            this.hasAttachments() ||
            this.input.readOnly
          )
            return
          if (insert) this.complete(choice, end)
          else this.run(choice, "/" + choice.name)
        }
        this.list.append(option)
      })
      this.list.scrollTop = 0
      const retained = picked ? choices.findIndex(item => "/" + item.name === picked) : -1
      if (retained >= 0) {
        this.moved = true
        this.highlight(retained)
      } else if (query.token && choices.length) this.highlight(Math.max(0, choices.indexOf(known!)))
      if (this.pending) this.status.textContent = tr("正在加载…")
      else if (this.failed) this.status.textContent = tr("未能加载主机指令。请稍后重试。")
      else if (!choices.length) this.status.textContent = tr("没有匹配的指令，按普通消息发送")
    }
    const pending = this.ensure()
    draw()
    void pending?.then(draw)
  }

  private complete(choice: SlashChoice, end: number) {
    const text = this.input.value
    const prefix = text.slice(0, text.length - text.trimStart().length) + "/" + choice.name
    const suffix = text.slice(end)
    this.close()
    this.input.value = prefix + (/^\s/.test(suffix) ? "" : " ") + suffix
    this.input.setSelectionRange(prefix.length + 1, prefix.length + 1)
    this.input.dispatchEvent(new Event("input", { bubbles: true }))
    this.input.focus()
  }

  private run(choice: SlashChoice, line: string) {
    this.close()
    this.execute(choice, line)
  }

  private highlight(index: number) {
    const items = this.list.children
    items[this.selected]?.setAttribute("aria-selected", "false")
    this.selected = index
    const element = items[index]
    element.setAttribute("aria-selected", "true")
    this.input.setAttribute("aria-activedescendant", element.id)
    element.scrollIntoView?.({ block: "nearest" })
  }

  keydown(event: KeyboardEvent) {
    if (
      this.root.hidden ||
      this.composing ||
      event.isComposing ||
      event.keyCode === 229 ||
      event.ctrlKey ||
      event.metaKey ||
      event.shiftKey ||
      event.altKey
    )
      return false
    if (!this.sameCaret() || this.hasAttachments()) {
      this.close()
      return false
    }
    const count = this.list.childElementCount
    const key = event.key
    if (key === "Escape") this.hideDraft()
    else if (count && (key === "ArrowDown" || key === "ArrowUp")) {
      this.moved = true
      this.highlight(
        key === "ArrowDown" ? (this.selected + 1) % count : this.selected <= 0 ? count - 1 : this.selected - 1,
      )
    } else if (this.selected >= 0 && key === "Enter" && (this.moved || this.caret !== this.text.length)) {
      if (!event.repeat) (this.list.children[this.selected] as HTMLButtonElement).click()
    } else return false
    event.preventDefault()
    return true
  }

  async submit(): Promise<boolean> {
    const text = this.input.value
    const query = parse(text)
    if (!query || this.hasAttachments()) return false
    if (!query.token) return !query.rest
    const version = this.version
    if (this.composing || this.submitting === version) return true
    this.submitting = version
    try {
      const local = exact(appCommands(), query.token)
      if (!local) await this.ensure()
      if (this.version !== version || this.input.value !== text || this.input.readOnly || this.hasAttachments())
        return true
      const all = this.commands()
      let choice = local ?? exact(all, query.token)
      if (choice?.kind === "skill") return false
      if (!choice && !this.subagent) {
        if (!this.id && !this.previous) choice = exact(builtins(), query.token)
        if (
          this.id &&
          (!this.scope || this.failed) &&
          (exact(builtins(), query.token) || exact(catalog(this.previous ?? []), query.token))
        ) {
          notify(this.scope ? tr("未能加载主机指令。请稍后重试。") : tr("正在同步对话…"))
          this.close()
          return true
        }
      }
      if (choice) {
        this.run(choice, "/" + choice.name + query.rest)
        return true
      }
      if (query.rest) return false
      const first = matches(this.visible(all), query.token)[0]
      if (!first) return false
      this.complete(first, text.length)
      return true
    } finally {
      if (this.submitting === version) this.submitting = undefined
    }
  }
}
