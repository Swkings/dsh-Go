import type { Session } from "./api"
import { tr } from "./i18n"
import type { ReplyIndex } from "./replyIndex"
import type { SessionDeletion } from "./sessionDeletion"
import { showFolderEditor } from "./sessionFolderEditor"
import { membership, type DrawerItem, type SessionFolders } from "./sessionFolders"
import type { PinAction, SessionPins } from "./sessionPins"
import { button, el, modal, notify } from "./ui"
import "./sessionFolderMoves.css"

export class SessionFolderMoves {
  readonly notice = el("div", "folder-moved")
  private state?: SessionFolders
  private replies?: ReplyIndex
  private rows: () => Session[] = () => []
  private refresh?: (versionsChanged: boolean) => void
  private picker?: HTMLDialogElement
  private selection?: HTMLDialogElement
  private undo?: { folders: SessionFolders["folders"]; created: boolean; timer: number }

  reset() {
    this.state = undefined
    this.picker?.close()
    this.selection?.close()
    this.dismiss()
  }

  observe(state: SessionFolders | undefined, items: DrawerItem[], archived: Set<string>, replies?: ReplyIndex) {
    if (this.undo && (state?.folders !== this.undo.folders || state.created !== this.undo.created)) this.dismiss()
    this.state = state
    const versionsChanged = this.replies !== replies
    this.replies = replies
    this.rows = () => {
      const rows: Session[] = []
      for (const item of items) {
        if (
          "row" in item &&
          !item.row.blank &&
          item.row.origin !== "subagent" &&
          !archived.has(item.row.sessionId)
        )
          rows.push(item.row)
      }
      // Search can show several physical versions. File one representative per group.
      return replies?.collapse(rows) ?? rows
    }
    this.refresh?.(versionsChanged)
  }

  select(
    state: SessionFolders,
    pins?: SessionPins,
    archive?: (ids: string[]) => void,
    deletion?: SessionDeletion,
  ) {
    const dialog = modal(pins?.pinned || deletion ? tr("批量管理对话") : tr("批量移动对话"))
    dialog.classList.add("folder-selection")
    const all = button(tr("全选"), undefined, "folder-select-all")
    const count = el("span", "muted")
    count.setAttribute("role", "status")
    const list = el("div", "folder-checks")
    const move = button(tr("移到文件夹"), undefined, "primary")
    const actions = el("div", "actions")
    const pin = button("", undefined, "session-pin")
    const archiveButton = button(tr("归档并停止运行中的任务"), undefined, "session-archive")
    actions.append(all, count, pin)
    if (archive) actions.append(archiveButton)
    actions.append(move)
    dialog.append(list, actions)
    const checked = new Set<string>()
    let rows: Session[] = []
    const group = (id: string) => this.replies?.drawerGroupId(id) ?? id
    let shownPins: ReadonlySet<string> | undefined
    let pinAction: PinAction | undefined
    let busy = false
    const update = () => {
      count.textContent = tr("已选 {0} 个对话", checked.size)
      all.textContent = checked.size && checked.size === rows.length ? tr("取消全选") : tr("全选")
      all.disabled = !rows.length || busy
      move.disabled = archiveButton.disabled = !checked.size || busy
      pinAction = pins?.action([...checked], group)
      pin.hidden = !pins?.pinned
      pin.textContent = pinAction?.label ?? tr("置顶")
      pin.disabled = !pinAction || busy
      list.inert = busy
      updateDeletion?.()
    }
    const display = (versionsChanged = false) => {
      if (!dialog.open || busy) return
      const next = this.rows()
      if (
        !versionsChanged &&
        shownPins === pins?.pinned &&
        list.childElementCount &&
        next.length === rows.length &&
        next.every((row, i) => row.sessionId === rows[i].sessionId && row.title === rows[i].title)
      )
        return
      const focused = rows.find((_, i) => list.children[i]?.contains(document.activeElement))?.sessionId
      rows = next
      const ids = new Set(rows.map(row => row.sessionId))
      const previous = checked.size
      for (const id of checked) if (!ids.has(id)) checked.delete(id)
      if (previous !== checked.size) this.picker?.close()
      list.replaceChildren()
      if (!rows.length) list.append(el("p", "muted", tr("当前列表没有可移动的对话。")))
      shownPins = pins?.pinned
      const pinned = new Set(Array.from(shownPins ?? [], group))
      const index = membership(state.folders, group)
      const names = new Map(state.folders.map(folder => [folder.id, folder.name]))
      for (const row of rows) {
        const input = el("input")
        input.type = "checkbox"
        input.checked = checked.has(row.sessionId)
        input.onchange = () => {
          if (input.checked) checked.add(row.sessionId)
          else checked.delete(row.sessionId)
          update()
        }
        const label = el("label")
        label.append(input, el("span", "", row.title || tr("未命名对话")))
        const name = names.get(index.folder(row.sessionId))
        const mark = pinned.has(group(row.sessionId)) ? tr("已置顶") : ""
        if (name || mark) label.append(el("small", "muted", [mark, name].filter(Boolean).join(" · ")))
        list.append(label)
        if (row.sessionId === focused) input.focus({ preventScroll: true })
      }
      update()
    }
    all.onclick = () => {
      const selectAll = checked.size !== rows.length
      checked.clear()
      if (selectAll) for (const row of rows) checked.add(row.sessionId)
      for (const input of list.querySelectorAll("input")) input.checked = !!checked.size
      update()
    }
    archiveButton.onclick = () => {
      if (!dialog.open || !checked.size || busy) return
      dialog.close()
      archive?.([...checked])
    }
    pin.onclick = async () => {
      if (!dialog.open || !pinAction || busy) return
      const action = pinAction
      busy = true
      update()
      const message = await action.run(() => dialog.open && this.selection === dialog)
      if (!dialog.open || this.selection !== dialog) return
      dialog.close()
      if (message) notify(message)
    }
    move.onclick = () => {
      if (!dialog.open || !checked.size) return
      this.choose(
        state,
        rows.filter(row => checked.has(row.sessionId)),
        dialog,
      )
    }
    this.selection = dialog
    this.refresh = display
    dialog.addEventListener("close", () => {
      if (dialog !== this.selection) return
      this.refresh = undefined
      this.selection = undefined
    })
    dialog.showModal()
    const updateDeletion = deletion?.attach(
      dialog,
      actions,
      () => [...checked],
      () => busy,
    )
    display()
    return dialog
  }

  choose(state: SessionFolders, rows: Session[], selection?: HTMLDialogElement) {
    const folders = state.folders
    const replies = this.replies
    const index = membership(folders, id => replies?.drawerGroupId(id) ?? id)
    const homes = new Set(rows.map(row => index.folder(row.sessionId)))
    const target = {
      title: selection ? tr("已选 {0} 个对话", rows.length) : rows[0].title || tr("未命名对话"),
      folderID: homes.size === 1 ? index.folder(rows[0].sessionId) : "",
      anyFiled: homes.size > 1,
    }
    const dialog = showFolderEditor(
      folders,
      edit => {
        if (state !== this.state || folders !== state.folders || (selection && !selection.open)) return
        // The reply index can finish loading while the destination is open.
        const current =
          replies === this.replies ? index : membership(folders, id => this.replies?.drawerGroupId(id) ?? id)
        const targets = rows.flatMap(row => current.targets(row.sessionId))
        selection?.close()
        const undo = state.moveSessions(edit, targets)
        const name =
          edit.kind === "create"
            ? edit.name
            : edit.kind === "assign" && folders.find(folder => folder.id === edit.id)?.name
        this.moved(state, name ? tr("已移到「{0}」", name) : tr("已移出文件夹"), undo)
      },
      target,
    )
    this.picker = dialog
    dialog.addEventListener("close", () => {
      if (dialog === this.picker) this.picker = undefined
    })
    return dialog
  }

  private dismiss() {
    if (!this.undo) return
    window.clearTimeout(this.undo.timer)
    this.undo = undefined
    this.notice.replaceChildren()
  }

  private moved(state: SessionFolders, text: string, undo: () => void) {
    this.dismiss()
    const buttonUndo = button(tr("撤销"))
    const message = el("span", "", text)
    message.setAttribute("role", "status")
    this.notice.replaceChildren(message, buttonUndo)
    const timer = window.setTimeout(() => this.dismiss(), 5000)
    this.undo = { folders: state.folders, created: state.created, timer }
    buttonUndo.onclick = () => {
      if (state !== this.state || this.undo?.timer !== timer) return
      this.dismiss()
      undo()
    }
  }
}
