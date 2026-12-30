import { System } from "@wailsio/runtime"
import { showChatAlertSettings } from "./chatAlertSettings"
import { turnProcessSwitch } from "./turnProcess"
import { chatSuggestionsSwitch } from "./chatSuggestions"
import { chatTextSizeButton, restoreChatTextSize, showChatTextSize } from "./chatTextSize"
import { tr } from "./i18n"
import { commandKey as mod, enterSends, isMac } from "./composerKeys"
import { Bell, ChevronsUpDown, Keyboard, LayoutGrid, MessageCircle, Moon, PanelLeft, Plus, Sun } from "lucide"
import type { Tool, ToolContext } from "./shell"
import { button, el, icon, iconButton, modal, setIconTitle } from "./ui"

function themeSwitch(signal: AbortSignal) {
  const key = "dsh-go.theme"
  const prefersDark = matchMedia("(prefers-color-scheme: dark)")
  const toggle = iconButton("", Sun)
  function apply() {
    const preference = localStorage.getItem(key)
    const dark = preference ? preference === "dark" : prefersDark.matches
    document.documentElement.dataset.theme = dark ? "dark" : "light"
    setIconTitle(toggle, dark ? tr("切换到浅色") : tr("切换到深色"))
    toggle.replaceChildren(icon(dark ? Sun : Moon))
  }
  function choose(mode: string) {
    if (mode) localStorage.setItem(key, mode)
    else localStorage.removeItem(key)
    apply()
  }
  function picker() {
    const label = el("label", "theme-mode", tr("主题"))
    const select = el("select")
    select.append(new Option(tr("跟随系统"), ""), new Option(tr("浅色"), "light"), new Option(tr("深色"), "dark"))
    select.value = localStorage.getItem(key) ?? ""
    select.onchange = () => choose(select.value)
    label.append(select)
    return label
  }
  toggle.onclick = () => choose(document.documentElement.dataset.theme === "dark" ? "light" : "dark")
  prefersDark.addEventListener("change", apply, { signal })
  apply()
  return { toggle, picker }
}

function shortcuts(settings?: Tool) {
  const dialog = modal(tr("键盘快捷键"))
  for (const [label, code] of [
    [tr("新建对话"), "N"],
    [tr("搜索对话"), "K"],
    [tr("切换侧栏"), "B"],
    [tr("切换页面"), "1 – 4"],
    [tr("所有工具"), "P"],
    ...(settings ? [[settings.label, ","]] : []),
    [tr("快捷键"), "/"],
  ]) {
    const row = el("div", "shortcut", label)
    row.append(el("kbd", "", mod + " + " + code))
    dialog.append(row)
  }
  if (settings) {
    const plain = enterSends()
    const send = el("div", "shortcut", tr("发送"))
    send.append(el("kbd", "", plain ? "Enter" : mod + " + Enter"))
    const newline = el("div", "shortcut", tr("换行"))
    newline.append(el("kbd", "", plain ? "Shift + Enter" : "Enter"))
    dialog.append(send, newline)
  }
  const stop = el("div", "shortcut", tr("在输入框中停止生成"))
  stop.append(el("kbd", "", tr("500 毫秒内连按两次 Esc")))
  dialog.append(stop)
  dialog.showModal()
}

export class Navigation {
  readonly sidebar = el("aside", "sidebar")
  readonly header = el("header", "app-header")
  readonly shade = button("", undefined, "shade")
  readonly host = button("", undefined, "host-picker")
  private title = el("h1", "truncate")
  private cwd = el("small", "truncate")
  private counter = el("span", "pending-count")
  private nav = el("nav")
  private more = button(tr("所有工具"), LayoutGrid)
  private newButton = iconButton(tr("新建对话 ({0}+N)", mod), Plus)
  private narrow = matchMedia("(max-width: 730px)")
  private close = iconButton(tr("收起侧栏"), PanelLeft)
  private expand = iconButton(tr("展开侧栏"), PanelLeft)
  private lifetime = new AbortController()
  private theme = themeSwitch(this.lifetime.signal)
  private connected = false
  private folded = false
  private showing = false
  private settingsDialog?: HTMLDialogElement
  private settingsContext?: ToolContext

  constructor(
    private tools: Tool[],
    history: HTMLElement,
    private open: (id: string) => void,
    newChat: () => void,
    search: () => void,
    mobile = false,
  ) {
    restoreChatTextSize()
    const brand = el("div", "brand")
    brand.append(el("i", "brand-tile"), "DSH Go", this.close)
    const chat = button(tr("对话"), MessageCircle)
    chat.append(this.counter)
    chat.dataset.id = "chat"
    chat.onclick = () => this.open("chat")
    this.nav.append(chat)
    for (const tool of tools.slice(0, 3)) {
      const entry = button(tool.label, tool.icon)
      entry.dataset.id = tool.id
      entry.onclick = () => this.open(tool.id)
      this.nav.append(entry)
    }
    this.more.onclick = () => this.allTools()
    if (!mobile) this.more.append(el("kbd", "", mod + " P"))
    this.nav.append(this.more)
    this.sidebar.append(brand, this.nav, history, this.host)
    this.shade.tabIndex = -1
    this.shade.setAttribute("aria-label", tr("收起侧栏"))
    this.shade.onclick = this.close.onclick = this.expand.onclick = () => this.toggle()
    const context = el("div", "page-title")
    context.append(this.title, this.cwd)
    const settings = mobile ? undefined : tools.find(tool => tool.id === "desktop-settings")
    const help = iconButton(tr("键盘快捷键"), Keyboard)
    help.hidden = mobile
    help.onclick = () => shortcuts(settings)
    this.newButton.onclick = newChat
    this.header.append(this.expand, context, this.newButton, help, this.theme.toggle)

    this.narrow.onchange = () => this.syncSidebar()
    this.syncSidebar()
    document.addEventListener(
      "keydown",
      e => {
        if (e.defaultPrevented || e.isComposing || e.keyCode === 229) return
        if (this.sidebar.closest("[inert]") || document.querySelector("dialog[open]")) return
        if (e.key === "Escape" && this.showing) this.toggle()
        if ((!e.ctrlKey && !e.metaKey) || e.altKey || e.shiftKey) return
        const key = e.key.toLowerCase()
        if (key === "b") this.toggle()
        else if (key === "n") newChat()
        else if (key === "k" && this.connected) {
          this.folded = false
          this.showing = this.narrow.matches
          this.syncSidebar()
          search()
        } else if (key === "," && settings && e.ctrlKey !== e.metaKey && e.metaKey === isMac) {
          if (!e.repeat && this.settingsContext) this.showSettings(settings, this.settingsContext)
        } else if (key === "/") shortcuts(settings)
        else if (key === "p") this.allTools()
        else if (/^[1-4]$/.test(key)) this.open(Number(key) === 1 ? "chat" : this.tools[Number(key) - 2].id)
        else return
        e.preventDefault()
      },
      { signal: this.lifetime.signal },
    )
  }

  // A shortcut overlays the current tool so its draft and subscriptions stay intact.
  private showSettings(settings: Tool, context: ToolContext) {
    const dialog = modal(settings.label)
    const content = el("section", "tool-list")
    dialog.append(content)
    this.trackSettings(dialog, settings.mount(content, context))
    dialog.showModal()
  }

  private trackSettings(dialog: HTMLDialogElement, dispose?: void | (() => void)) {
    this.settingsDialog = dialog
    dialog.addEventListener(
      "close",
      () => {
        if (this.settingsDialog === dialog) this.settingsDialog = undefined
        dispose?.()
      },
      { once: true },
    )
  }

  destroy() {
    this.settingsDialog?.close()
    this.narrow.onchange = null
    this.lifetime.abort()
  }

  setHost(label: string, canChat = !!label, offline = false) {
    this.connected = canChat
    const status = el("div", "host-label")
    status.append(
      el("strong", "truncate", label || tr("尚未连接")),
      el(
        "small",
        "",
        offline ? tr("已断线") : label ? (canChat ? tr("管理连接") : tr("仅 Agent 和蜂巢")) : tr("连接主机"),
      ),
    )
    this.host.replaceChildren(
      el("span", "dot" + (label && !offline ? " online" : "")),
      status,
      icon(ChevronsUpDown, 16),
    )
    this.host.title = label || tr("连接主机")
    this.updateNewButton()
  }

  select(id: string, context?: ToolContext) {
    this.settingsDialog?.close()
    this.settingsContext = id === "desktop-settings" ? undefined : context
    this.showing = false
    this.syncSidebar()
    for (const entry of this.nav.querySelectorAll("button")) {
      const current =
        entry.dataset.id === id || (entry === this.more && this.tools.slice(3).some(t => t.id === id))
      if (current) entry.setAttribute("aria-current", "page")
      else entry.removeAttribute("aria-current")
    }
    this.updateNewButton()
  }

  setTitle(title: string, cwd = "") {
    this.title.textContent = title
    this.title.title = title
    this.cwd.textContent = cwd
    this.cwd.title = cwd
  }

  setPending(count: number) {
    this.counter.textContent = count ? String(count) : ""
  }

  private updateNewButton() {
    this.newButton.hidden = !this.connected
  }

  private toggle() {
    if (this.narrow.matches) this.showing = !this.showing
    else this.folded = !this.folded
    this.syncSidebar()
    if (!this.sidebar.hidden) this.close.focus()
    else this.expand.focus()
  }

  private syncSidebar() {
    const narrow = this.narrow.matches
    this.sidebar.hidden = narrow ? !this.showing : this.folded
    this.shade.hidden = !narrow || !this.showing
    this.expand.hidden = !this.sidebar.hidden
    this.header.closest("main")?.toggleAttribute("inert", !this.shade.hidden)
  }

  allTools() {
    const dialog = modal(tr("所有工具"))
    dialog.className = "tool-dialog"
    const groups = new Map<string, HTMLElement>()
    for (const tool of this.tools) {
      const group = tool.group ?? ""
      let list = groups.get(group)
      if (!list) {
        list = el("div", "tool-grid")
        if (group) dialog.append(el("h3", "", group))
        dialog.append(list)
        groups.set(group, list)
      }
      const entry = button(tool.label, tool.icon)
      entry.onclick = () => {
        dialog.close()
        this.open(tool.id)
      }
      list.append(entry)
    }
    const appearance = groups.get(tr("个性化"))
    if (appearance) {
      const setting = (entry: HTMLButtonElement, show: () => HTMLDialogElement) => {
        entry.onclick = () => {
          dialog.close()
          if (!this.shade.hidden) this.toggle()
          this.trackSettings(show())
        }
        appearance.append(entry)
      }
      appearance.append(this.theme.picker(), chatSuggestionsSwitch(dialog), turnProcessSwitch(dialog))
      if (System.IsMobile()) setting(button(tr("对话通知"), Bell), showChatAlertSettings)
      setting(chatTextSizeButton(), showChatTextSize)
    }
    dialog.showModal()
  }
}
