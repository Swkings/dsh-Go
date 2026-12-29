import { Archive, FolderInput, GitFork, Pin, Trash2 } from "lucide"
import { api, type Session } from "./api"
import { reportFork } from "./fork"
import type { PinAction } from "./sessionPins"
import { tr } from "./i18n"
import { button, el, errorText, modal, notify } from "./ui"

interface Actions {
  open(id: string): void
  refresh(): Promise<void>
  unfile(): void
  removed(id: string): void
  move?: () => void
  pin?: PinAction
  archive?: (ids: string[]) => void
}

export function showSessionEditor(session: Session, on: Actions) {
  const dialog = modal(tr("管理对话"))
  const form = el("form", "session-form")
  const title = el("input")
  title.value = session.title || ""
  title.placeholder = tr("对话标题")
  title.setAttribute("aria-label", title.placeholder)
  title.required = true
  const problem = el("p", "problem")
  problem.setAttribute("role", "alert")
  const actions = el("div", "actions")
  const save = button(tr("保存"), undefined, "primary")
  save.type = "submit"
  actions.append(save)
  form.append(title, el("code", "", session.cwd || session.sessionId), problem, actions)
  dialog.append(form)
  dialog.showModal()
  title.select()

  let busy = false
  async function run(action: () => Promise<void>) {
    if (!dialog.open || busy) return
    busy = true
    for (const b of actions.querySelectorAll("button")) b.disabled = true
    try {
      await action()
      dialog.close()
    } catch (e) {
      busy = false
      problem.textContent = errorText(e)
      for (const b of actions.querySelectorAll("button")) b.disabled = false
    }
  }
  form.onsubmit = e => {
    e.preventDefault()
    const text = title.value.trim()
    if (!text) {
      problem.textContent = tr("请输入对话标题")
      return
    }
    void run(async () => {
      await api.rename(session.sessionId, text)
      await on.refresh()
    })
  }
  if (session.origin !== "subagent") {
    const archive = on.archive
    if (archive) {
      const item = button(tr("归档并停止运行中的任务"), Archive, "session-archive")
      item.onclick = () => {
        if (!dialog.open || busy) return
        dialog.close()
        archive([session.sessionId])
      }
      actions.prepend(item)
    }
    const action = on.pin
    if (action) {
      const pin = button(action.label, Pin, "session-pin")
      actions.prepend(pin)
      pin.onclick = () =>
        run(async () => {
          const message = await action.run(() => dialog.open)
          if (message) notify(message)
        })
    }
    const moveSession = on.move
    if (moveSession) {
      const move = button(tr("移到文件夹"), FolderInput, "session-folder-move")
      actions.prepend(move)
      move.onclick = () => {
        if (!dialog.open) return
        dialog.close()
        moveSession()
      }
    }
    const fork = button(tr("分叉对话"), GitFork)
    fork.title = tr("保留原对话，从最近已结束的回合创建新对话")
    actions.prepend(fork)
    fork.onclick = () =>
      run(async () => {
        const result = await api.fork(session.sessionId, null)
        if (!dialog.open) return
        on.open(result.sessionId)
        void on.refresh()
        reportFork(result)
      })
  }
  async function allowDelete() {
    try {
      if (!(await api.canDelete()) || !dialog.open) return
      const remove = button(tr("删除"), Trash2, "danger")
      remove.disabled = busy
      actions.prepend(remove)
      remove.onclick = () => {
        const confirm = button(tr("确认删除"), Trash2, "danger")
        form.replaceChildren(
          el("p", "", tr("从主机永久删除「{0}」？此操作无法撤销。", session.title || session.sessionId)),
          problem,
          actions,
        )
        actions.replaceChildren(confirm)
        confirm.onclick = () =>
          run(async () => {
            await api.delete(session.sessionId)
            on.unfile()
            if (!dialog.open) return
            on.removed(session.sessionId)
            await on.refresh()
            notify(tr("已删除对话"))
          })
      }
    } catch (e) {
      problem.textContent = errorText(e)
    }
  }
  void allowDelete()
  return dialog
}
