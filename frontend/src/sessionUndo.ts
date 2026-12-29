import type { Session } from "./api"
import type { SessionArchive } from "./sessionArchive"
import { tr } from "./i18n"
import { button, el, notify } from "./ui"
import "./sessionUndo.css"

type View = {
  archive?: SessionArchive
  rows: Session[]
  archived: Set<string>
  busy: boolean
  active: string
  revision: number
}

export class SessionUndo {
  readonly hidden = new Set<string>()
  private owner?: { scope: string }
  private waiting?: { close: () => void; commit: () => void }

  constructor(
    private view: () => View,
    private open: (id: string) => void,
    private render: () => void,
    private refresh: () => void,
  ) {}

  reset(scope?: string) {
    this.waiting?.close()
    this.hidden.clear()
    this.owner = scope ? { scope } : undefined
  }

  suspend() {
    this.reset(this.owner?.scope)
  }

  action() {
    // A dialog may outlive a reconnect, even to the very same Host.
    const owner = this.owner
    const archive = this.view().archive
    if (!owner || !archive?.pins.pinned) return
    return (ids: string[]) => {
      if (owner !== this.owner || document.hidden || !ids.length) return
      const { rows, busy, archived, active, revision } = this.view()
      const eligible = new Set(
        rows.filter(row => !row.blank && row.origin !== "subagent").map(row => row.sessionId),
      )
      if (
        busy ||
        !archive.pins.pinned ||
        ids.some(id => !eligible.has(id) || archived.has(id) || this.hidden.has(id))
      ) {
        notify(tr("列表已变化，请重新选择对话。"))
        return
      }
      this.waiting?.commit()
      for (const id of ids) this.hidden.add(id)
      const selected = ids.includes(active)
      const restore = () => {
        const now = this.view()
        // Only undo our own clearing of the active conversation.
        if (selected && now.revision === revision + 1 && !now.active && !now.archived.has(active))
          this.open(active)
      }
      const banner = el("div", "session-archive-undo")
      const message = el(
        "span",
        "",
        tr("即将归档 {0} 个对话并停止运行中的任务。4 秒内可撤销，切到后台或再次归档将立即提交。", ids.length),
      )
      message.setAttribute("role", "status")
      const undo = button(tr("撤销"))
      banner.append(message, undo)
      const hide = () => {
        if (document.hidden) void commit()
      }
      const close = () => {
        this.waiting = undefined
        window.clearTimeout(timer)
        document.removeEventListener("visibilitychange", hide)
        window.removeEventListener("pagehide", commit)
        banner.remove()
      }
      const release = () => {
        for (const id of ids) this.hidden.delete(id)
      }
      const commit = async () => {
        if (this.waiting?.close !== close) return
        close()
        const known = this.view().archived
        const request = ids.filter(id => !known.has(id))
        const confirmed = request.length
          ? await archive.submit(owner.scope, request, () => this.owner === owner)
          : []
        if (this.owner !== owner) return
        release()
        // A newer workspace frame takes precedence over a delayed RPC reply.
        if (confirmed) for (const id of confirmed) known.add(id)
        const count = ids.filter(id => known.has(id)).length
        if (count < ids.length) {
          if (confirmed && !known.has(active)) restore()
          notify(tr("已确认归档 {0} 个，{1} 个未确认。请核对列表。", count, ids.length - count))
        }
        this.render()
        this.refresh()
      }
      undo.onclick = () => {
        if (this.waiting?.close !== close) return
        close()
        release()
        restore()
        this.render()
      }
      this.waiting = { close, commit }
      const timer = window.setTimeout(commit, 4000)
      document.addEventListener("visibilitychange", hide)
      window.addEventListener("pagehide", commit)
      document.body.append(banner)
      if (selected) this.open("")
      this.render()
    }
  }
}
