import { TextCursorInput } from "lucide"
import { tr } from "./i18n"
import { button, el, notify } from "./ui"
import "./chatQuickActions.css"

export type QuickText = { label: string; text: string }

export class ChatQuickActions {
  readonly root = el("div", "chat-quick-actions")
  private items: readonly QuickText[] = []

  constructor(private insert: (text: string) => boolean) {
    this.root.hidden = true
    this.root.setAttribute("role", "group")
  }

  update(items: readonly QuickText[]) {
    if (
      this.items.length === items.length &&
      items.every(({ label, text }, i) => label === this.items[i].label && text === this.items[i].text)
    )
      return
    this.items = items
    this.relabel()
  }

  relabel() {
    this.root.replaceChildren()
    this.root.hidden = !this.items.length
    const caption = tr("主机快捷文本")
    this.root.setAttribute("aria-label", caption)
    if (this.root.hidden) return
    const list = el("div")
    this.root.append(el("small", "", caption), list)
    for (const { label, text } of this.items) {
      const item = button(label, TextCursorInput)
      item.title = tr("将“{0}”插入草稿，不会发送", label)
      item.setAttribute("aria-label", item.title)
      item.onclick = () => {
        if (document.hidden || !item.isConnected || !this.root.contains(item)) return
        if (!this.insert(text)) notify(tr("输入框正忙或正在编辑命令，无法插入快捷文本。"))
      }
      list.append(item)
    }
  }
}
