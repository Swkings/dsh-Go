import { Trash2 } from "lucide"
import { api, type Session } from "./api"
import { tr } from "./i18n"
import { maskSecrets } from "./privacy"
import type { SessionArchive } from "./sessionArchive"
import type { DrawerItem } from "./sessionFolders"
import { button, el, modal, notify } from "./ui"

function reason(code: string) {
  switch (code) {
    case "checking":
      return tr("正在检查主机是否支持永久删除…")
    case "unsupported":
      return tr("这台主机不支持永久删除。")
    case "unavailable":
    case "check-unavailable":
    case "inventory-unavailable":
      return tr("暂时无法检查删除条件，请刷新或重新连接。")
    case "inventory-changed":
      return tr("列表已变化，请重新选择对话。")
    case "session-active":
      return tr("请先停止正在运行的任务。")
    case "session-related":
      return tr("请先解除关联的定时任务。")
    case "writer-held":
      return tr("其他进程正在写入此对话，请稍后再试。")
    case "not-found":
      return tr("主机上找不到此对话，请刷新列表。")
    case "busy":
      return tr("正在删除对话…")
    case "not-attempted":
      return tr("尚未执行删除，请核对列表。")
    case "connection-lost":
    case "protocol-error":
      return tr("删除结果未知，已停止后续删除。请刷新列表核对。")
    default:
      return tr("主机未确认删除")
  }
}

type Target = { id: string; title: string }

function entry({ id, title }: Target) {
  const item = el("li", "", title)
  item.append(el("br"), el("code", "muted", maskSecrets(id)))
  return item
}

function review(chosen: Target[], problem: () => string, submit: () => Promise<Map<string, string> | undefined>) {
  const dialog = modal(tr("永久删除 {0} 个对话？", chosen.length))
  dialog.classList.add("session-delete-review")
  const list = el("ul")
  list.append(...chosen.map(entry))
  const info = el("p", "problem")
  info.setAttribute("role", "status")
  const cancel = button(tr("取消"))
  cancel.onclick = () => dialog.close()
  const confirm = button(tr("确认删除"), Trash2, "danger")
  const buttons = el("div", "actions")
  buttons.append(cancel, confirm)
  dialog.append(
    el(
      "p",
      "",
      tr("将从主机永久删除以下对话及其子代理对话，无法撤销。分叉对话、文件、共享附件和云端分享会保留。"),
    ),
    list,
    info,
    buttons,
  )
  const update = () => {
    if (!dialog.open || !confirm.onclick) return
    const code = problem()
    confirm.disabled = !!code
    info.textContent = code ? reason(code) : ""
  }
  confirm.onclick = async () => {
    if (!dialog.open) return
    update()
    if (confirm.disabled) return
    confirm.onclick = null
    const dismiss = dialog.querySelector<HTMLButtonElement>("header button")!
    dismiss.disabled = true
    dialog.oncancel = e => e.preventDefault()
    buttons.replaceChildren()
    info.textContent = reason("busy")
    const failures = await submit()
    if (!failures || !dialog.open) return
    dismiss.disabled = false
    dialog.oncancel = null
    const title = tr("已删除 {0} 个，未确认 {1} 个", chosen.length - failures.size, failures.size)
    dialog.setAttribute("aria-label", title)
    dialog.querySelector("h2")!.textContent = title
    list.replaceChildren()
    for (const target of chosen) {
      const code = failures.get(target.id)
      if (!code) continue
      const item = entry(target)
      item.append(el("div", "problem", reason(code) + " (" + code + ")"))
      list.append(item)
    }
    const done = button(tr("完成"), undefined, "primary")
    done.onclick = () => dialog.close()
    dialog.replaceChildren(dialog.querySelector("header")!, list, done)
    done.focus()
  }
  dialog.showModal()
  cancel.focus()
  update()
  return { dialog, update }
}

export class SessionDeletion {
  private rows = new Map<string, Session>()
  private archived = new Set<string>()
  private ready = false
  private control?: { update: () => void; probe: () => void; close: () => void }

  constructor(
    private host: SessionArchive,
    private pending: Set<string>,
    private removed: (id: string) => void,
    private refresh: () => void,
  ) {}

  observe(items: DrawerItem[], archived: Set<string>) {
    this.rows.clear()
    for (const item of items) if ("row" in item) this.rows.set(item.row.sessionId, item.row)
    this.archived = archived
    this.control?.update()
  }

  // A new event stream can change capability on the same HTTP connection.
  online(ready: boolean) {
    this.ready = ready
    this.control?.probe()
  }

  close() {
    this.control?.close()
    this.control = undefined
  }

  private blocked(id: string, archived: boolean) {
    const row = this.rows.get(id)
    if (
      !row ||
      row.blank ||
      row.origin === "subagent" ||
      row.deletionUnknown ||
      this.pending.has(id) ||
      this.archived.has(id) !== archived
    )
      return "inventory-changed"
    return row.running ? "session-active" : ""
  }

  private async submit(connection: string, ids: string[], archived: boolean, current: () => boolean) {
    const failures = new Map<string, string>()
    let stop = false
    for (const id of ids) {
      if (!current()) return
      let code = stop ? "not-attempted" : this.blocked(id, archived)
      if (!code) {
        try {
          code = await api.delete(connection, id)
        } catch {
          code = "connection-lost"
        }
      }
      if (!current()) return
      if (code === "deleted") {
        this.removed(id)
        continue
      }
      // A missing receipt may follow a committed write.
      if (code === "connection-lost" || code === "protocol-error") stop = true
      failures.set(id, code)
    }
    this.refresh()
    return failures
  }

  attach(
    parent: HTMLDialogElement,
    actions: HTMLElement,
    selection: () => string[],
    busy: () => boolean,
    archived = false,
  ) {
    const remove = button(tr("永久删除"), Trash2, "danger session-delete")
    const hint = el("small", "muted")
    hint.setAttribute("role", "status")
    actions.prepend(remove)
    actions.after(hint)
    let warning = "checking"
    let connection = ""
    let checking = 0
    let confirmation: ReturnType<typeof review> | undefined
    let deleting = false
    const current = () => parent.open && this.control === control && this.host.current()
    const problem = (ids: string[]) => {
      if (deleting) return "busy"
      if (!current() || !this.ready) return "check-unavailable"
      if (warning) return warning
      for (const id of ids) {
        const code = this.blocked(id, archived)
        if (code) return code
      }
      return ""
    }
    const update = () => {
      const ids = selection()
      const code = problem(ids)
      remove.disabled = !ids.length || !!code || busy()
      hint.textContent = code ? reason(code) : ""
      hint.hidden = !code
      confirmation?.update()
    }
    const probe = async () => {
      const version = ++checking
      warning = "checking"
      update()
      if (!this.ready) return
      connection = await this.host.connection
      if (version !== checking || !current()) return
      let code = "check-unavailable"
      if (connection) {
        try {
          code = (await api.canDelete(connection)) ? "" : "unsupported"
        } catch {
          // A failed probe is not an explicit refusal.
        }
      }
      if (version !== checking || !current()) return
      warning = code
      update()
    }
    const close = () => {
      confirmation?.dialog.close()
      parent.close()
    }
    const control = (this.control = { update, probe, close })
    parent.addEventListener("close", () => {
      confirmation?.dialog.close()
      if (this.control === control) this.control = undefined
    })
    remove.onclick = () => {
      const ids = selection()
      if (confirmation?.dialog.open || busy() || !ids.length || problem(ids)) return
      const chosen = ids.map(id => ({ id, title: this.rows.get(id)!.title || tr("未命名对话") }))
      const check = () => {
        const now = selection()
        if (busy() || ids.length !== now.length || ids.some((id, i) => id !== now[i])) return "inventory-changed"
        return problem(ids)
      }
      confirmation = review(chosen, check, async () => {
        deleting = true
        update()
        const result = await this.submit(connection, ids, archived, current)
        if (!result || !current()) return
        deleting = false
        if (!result.size) {
          close()
          notify(tr("已永久删除 {0} 个对话", ids.length))
          return
        }
        update()
        return result
      })
    }
    void probe()
    return update
  }
}
