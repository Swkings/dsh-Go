import { api } from "./api"
import type { SessionDeletion } from "./sessionDeletion"
import { SessionPins } from "./sessionPins"
import { tr } from "./i18n"
import { button, el, modal } from "./ui"

const unverified = () => tr("无法确认对话是否已恢复，请重新查看归档列表。")

export class SessionArchive {
  // Capture the connection when the lists bind, never from a later confirmation.
  readonly connection = api.promptConnection().catch(() => "")

  readonly pins: SessionPins

  constructor(readonly current: () => boolean) {
    this.pins = new SessionPins(this.connection, current)
  }

  async submit(scope: string, ids: string[], valid: () => boolean) {
    const connection = await this.connection
    if (!connection || !this.current() || !valid() || !this.pins.pinned) return
    try {
      const confirmed = await api.archiveSessions(connection, scope, ids)
      if (this.current()) return confirmed
    } catch {
      // The host or the list connection changed. Never replay an uncertain write.
    }
  }

  async restore(id: string, visible: () => boolean, done?: () => void) {
    const connection = await this.connection
    if (!this.current() || !visible()) return
    if (!connection) throw new Error(unverified())
    try {
      await api.unarchiveSession(connection, id)
    } catch {
      if (this.current() && visible()) throw new Error(unverified())
      return
    }
    if (this.current() && visible()) done?.()
  }

  confirm(id: string, title: string, open: (id: string) => void, deletion?: SessionDeletion) {
    const dialog = modal(tr("已归档"))
    const problem = el("p", "problem")
    problem.setAttribute("role", "alert")
    const actions = el("div", "actions")
    const cancel = button(tr("取消"))
    cancel.onclick = () => dialog.close()
    const confirm = button(tr("恢复并打开"), undefined, "primary")
    confirm.onclick = async () => {
      confirm.disabled = true
      try {
        await this.restore(
          id,
          () => dialog.open,
          () => {
            dialog.close()
            open(id)
          },
        )
      } catch {
        problem.textContent = unverified()
      }
    }
    actions.append(cancel, confirm)
    dialog.append(el("p", "", tr("恢复「{0}」后，对话将重新出现在最近对话中。", title)), problem, actions)
    dialog.showModal()
    deletion?.attach(
      dialog,
      actions,
      () => [id],
      () => confirm.disabled,
      true,
    )
    return dialog
  }
}
