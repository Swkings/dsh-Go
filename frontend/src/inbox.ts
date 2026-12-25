import { CornerUpLeft, Pencil, RefreshCw, StepForward } from "lucide"
import type { Inbox as State, InboxItem } from "../bindings/github.com/Swkings/dsh-Go/internal/dsh/models"
import { api } from "./api"
import { tr } from "./i18n"
import { maskSecrets } from "./privacy"
import { button, copyButton, el, errorText, iconButton, modal } from "./ui"
import "./inbox.css"

function failure(error: unknown) {
  const reason = errorText(error)
  if (reason.includes("session/steer-unavailable")) return tr("当前轮已不能插入消息。")
  if (/session\/(inbox-changed|queue-item-not-found)/.test(reason)) return tr("消息已变更或已被取走，请核对队列。")
  return tr("主机未确认操作结果。请核对队列，不要重复发送。")
}

export class Inbox {
  readonly root = el("section", "inbox")
  private id = ""
  private generation = 0
  private running = false
  private busy = false
  private dirty = false
  private state?: State
  private issue = ""
  private returned = ""
  private dialog?: HTMLDialogElement

  constructor(
    private restoreText: (text: string) => boolean,
    private idle?: (value: boolean) => void,
  ) {}

  reset() {
    this.idle?.(false)
    this.generation++
    this.id = this.issue = this.returned = ""
    this.busy = this.dirty = this.running = false
    this.dialog?.close()
    this.dialog = this.state = undefined
    this.root.inert = false
    this.root.replaceChildren()
  }

  open(id: string, running: boolean) {
    this.reset()
    this.id = id
    this.refresh(running)
  }

  relabel() {
    this.render()
  }

  refresh(running = this.running) {
    this.running = running
    if (!this.id) return
    if (this.busy) {
      this.dirty = true
      return
    }
    void this.sync()
  }

  // Queue splices can arrive during the write or its readback. Coalesce those
  // notifications into one more read, never another mutation.
  private async sync(item?: InboxItem, action = "", text = "") {
    const generation = this.generation
    const scope = this.state?.scope
    if (item && (!scope || this.busy || !this.has(item))) return
    this.idle?.(false)
    this.busy = true
    this.root.inert = true
    try {
      const next = item
        ? await api.updateInbox(this.id, scope!, item.id, item.revision, action, text)
        : await api.inbox(this.id)
      if (this.generation !== generation) return
      if (scope && next.scope !== scope) {
        this.reset()
        return
      }
      this.state = next
      if (item) {
        this.issue = ""
        if (
          action === "remove" &&
          item.text &&
          item.text === maskSecrets(item.text) &&
          !this.restoreText(item.text)
        )
          this.returned = item.text
      }
      if (next.readFailed) this.issue = tr("已确认操作，但无法重新读取队列。")
    } catch (error) {
      if (this.generation !== generation) return
      this.state = undefined
      if (item) {
        this.issue = failure(error)
        this.dirty = true
      } else this.issue ||= tr("未能读取待投递消息。")
    } finally {
      if (this.generation === generation) {
        this.busy = false
        this.root.inert = false
        this.render()
        if (this.dirty) {
          this.dirty = false
          this.refresh()
        } else {
          this.idle?.(
            !this.running && !!this.state?.supported && !this.state.readFailed && !this.state.items?.length,
          )
        }
      }
    }
  }

  private has(item: InboxItem) {
    return this.state?.items?.some(row => row.id === item.id && row.revision === item.revision)
  }

  private confirm(item: InboxItem, editing: boolean) {
    const generation = this.generation
    const title = editing ? tr("编辑待投递消息") : tr("撤回消息")
    const dialog = modal(title)
    this.dialog = dialog
    const text = el("textarea")
    text.rows = 5
    text.value = maskSecrets(item.text)
    text.setAttribute("aria-label", title)
    text.readOnly = !editing
    const submit = button(editing ? tr("保存修改") : tr("撤回消息"), undefined, editing ? "primary" : "danger")
    const invalid = () => {
      submit.disabled = editing && (!text.value.trim() || text.value === item.text)
    }
    invalid()
    text.oninput = invalid
    submit.onclick = () => {
      dialog.close()
      if (this.generation !== generation) return
      if (this.busy || !this.has(item)) {
        this.issue = tr("消息已变更或已被取走，请核对队列。")
        this.render()
        return
      }
      void this.sync(item, editing ? "edit" : "remove", editing ? text.value : "")
    }
    dialog.classList.add("inbox-dialog")
    if (editing || item.text) dialog.append(text)
    if (!editing) {
      const warning = item.attachments || maskSecrets(item.text) !== item.text
      dialog.append(
        el(
          "p",
          "muted",
          warning ? tr("附件和被遮挡的文字无法恢复到草稿。仍要撤回吗？") : tr("确认撤回后，文字会放回草稿。"),
        ),
      )
    }
    dialog.append(submit)
    dialog.addEventListener("close", () => {
      if (this.dialog === dialog) this.dialog = undefined
    })
    dialog.showModal()
    if (editing) text.focus()
  }

  private render() {
    this.root.replaceChildren()
    this.root.setAttribute("aria-label", tr("待投递消息"))
    if (this.issue) {
      const issue = el("div", "inbox-line problem", this.issue)
      issue.setAttribute("role", "alert")
      const retry = button(tr("刷新"), RefreshCw)
      retry.onclick = () => {
        this.issue = ""
        this.refresh()
      }
      issue.append(retry)
      this.root.append(issue)
    }
    if (this.returned) {
      const returned = this.returned
      const back = button(tr("放回草稿"))
      back.onclick = () => {
        if (this.root.contains(back) && this.restoreText(returned)) {
          this.returned = ""
          this.render()
        }
      }
      const row = el("div", "inbox-line")
      row.append(
        el("small", "", tr("已撤回")),
        el("span", "", returned),
        copyButton(() => returned),
        back,
      )
      this.root.append(row)
    }
    for (const item of this.state?.items || []) {
      const row = el("div", "inbox-line")
      const slot = item.slot === "next-step" ? tr("下一步") : tr("下一轮")
      const text = maskSecrets(item.text)
      const label = item.background ? tr("后台作业") : text
      row.append(el("small", "", slot), el("span", "", label))
      if (item.attachments) row.append(el("small", "", tr("附件 × {0}", item.attachments)))
      if (item.human) {
        if (item.slot === "next-turn" && this.running) {
          const steer = iconButton(tr("插入当前轮"), StepForward)
          steer.onclick = () => {
            if (this.root.contains(row)) void this.sync(item, "steer")
          }
          row.append(steer)
        }
        if (!item.attachments && text === item.text) {
          const edit = iconButton(tr("编辑待投递消息"), Pencil)
          edit.onclick = () => {
            if (this.root.contains(row)) this.confirm(item, true)
          }
          row.append(edit)
        }
        const undo = iconButton(tr("撤回消息"), CornerUpLeft)
        undo.disabled = !!this.returned
        undo.onclick = () => {
          if (this.root.contains(row)) this.confirm(item, false)
        }
        row.append(undo)
      }
      this.root.append(row)
    }
  }
}
