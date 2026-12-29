import { Maximize2 } from "lucide"
import { tr } from "./i18n"
import { button, el, iconButton, setIconTitle } from "./ui"
import "./composerEditor.css"

export class ComposerEditor {
  readonly root = el("div", "compose-input")
  readonly expand = iconButton("", Maximize2)
  private dialog?: HTMLDialogElement

  constructor(
    private input: HTMLTextAreaElement,
    private beforeOpen: () => void,
    private afterClose: () => void,
    private composing: () => boolean,
  ) {
    this.expand.classList.add("expand-draft")
    this.expand.setAttribute("aria-haspopup", "dialog")
    this.expand.onclick = () => this.open()
    this.expand.onmousedown = e => e.preventDefault()
    this.root.append(input, this.expand)
    this.relabel()
  }

  get active() {
    return !!this.dialog
  }

  relabel() {
    setIconTitle(this.expand, tr("全屏编辑草稿"))
    if (this.dialog) {
      this.dialog.setAttribute("aria-label", tr("编辑草稿"))
      this.dialog.querySelector("h2")!.textContent = tr("编辑草稿")
      this.dialog.querySelector("button")!.textContent = tr("完成")
    }
  }

  // A short click still picks files. Commit a long press only on release,
  // and disarm it if the pointer strays from its original position.
  bindAttachment(attach: HTMLButtonElement, picker: HTMLInputElement) {
    let start: PointerEvent | undefined
    let moved = false
    attach.onpointerdown = e => {
      start = e
      moved = false
    }
    attach.onpointermove = e => {
      if (start && Math.hypot(e.clientX - start.clientX, e.clientY - start.clientY) > 32) moved = true
    }
    attach.onpointercancel = () => (start = undefined)
    attach.onclick = e => {
      if (e.detail && start && !this.expand.disabled) {
        if (moved) return
        if (e.timeStamp - start.timeStamp >= 500) return this.open()
      }
      picker.click()
    }
  }

  private open() {
    if (this.dialog || this.expand.disabled) return
    this.beforeOpen()
    const dialog = el("dialog", "draft-editor")
    const header = el("header")
    const done = button(tr("完成"))
    header.append(el("h2", "", tr("编辑草稿")), done)
    dialog.setAttribute("aria-label", tr("编辑草稿"))
    done.onclick = () => this.close(true)
    dialog.oncancel = e => {
      e.preventDefault()
      if (!this.composing()) this.close(true)
    }
    dialog.onclose = () => {
      if (this.dialog === dialog) this.close()
    }
    this.dialog = dialog
    // Keep the same field, form, draft and paste handlers. Only its layout changes.
    const { selectionStart, selectionEnd, selectionDirection } = this.input
    this.root.append(dialog)
    dialog.append(header, this.input)
    dialog.showModal()
    this.input.focus()
    this.input.setSelectionRange(selectionStart, selectionEnd, selectionDirection)
  }

  close(refocus = false) {
    const dialog = this.dialog
    if (!dialog) return
    this.dialog = undefined
    const { selectionStart, selectionEnd, selectionDirection } = this.input
    if (dialog.open) dialog.close()
    this.root.prepend(this.input)
    dialog.remove()
    this.afterClose()
    if (refocus) this.input.focus()
    this.input.setSelectionRange(selectionStart, selectionEnd, selectionDirection)
    // WebKit can leave the last line clipped after restoring the compact height.
    if (refocus && selectionStart === this.input.value.length) this.input.scrollTop = this.input.scrollHeight
  }
}
