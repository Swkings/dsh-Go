import * as service from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { Character } from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { button, el } from "../ui"
import { row } from "./common"
import { tavernError } from "./tavernError"

export function confirmShelfDeletion(
  dialog: HTMLDialogElement,
  owner: Character,
  room: { id: string; title: string } | undefined,
  refresh: (gone: (shelf: Character[]) => boolean) => Promise<void>,
) {
  dialog.classList.add("tavern-delete-library")
  const cardID = owner.card.id
  const name = maskSecrets(owner.card.name)
  const target = room ? tr("对话「{0}」 · {1}", maskSecrets(room.title), name) : tr("角色「{0}」", name)
  const problem = el("p", "problem")
  problem.setAttribute("role", "alert")
  const cancel = button(tr("取消"), undefined, "tavern-delete-cancel")
  const confirm = button(tr("确认删除"), undefined, "danger tavern-delete-confirm")
  const host = !room && owner.chats?.some(chat => chat.groupTitle)
  const warning = host
    ? tr("请先删除该角色主持的群聊，再删除角色。")
    : room
      ? tr("将永久删除这段对话的初始记录、全部分支和隐藏消息。此操作无法撤销。")
      : tr(
          "将永久删除角色卡、名下的 {0} 段对话及其全部分支。该角色也将退出其他群聊，已有发言仍会保留。此操作无法撤销。",
          owner.chats?.length ?? 0,
        )
  dialog.append(
    el("p", "", target),
    el("p", "muted", room?.id ?? cardID),
    el("p", "", room || host ? warning : warning + " " + tr("该角色的本机草稿也会删除。")),
    problem,
    row(cancel, confirm),
  )
  confirm.hidden = !!host
  dialog.oncancel = e => {
    if (dialog.inert) e.preventDefault()
  }
  cancel.onclick = () => dialog.close()
  confirm.onclick = async () => {
    if (!dialog.open || dialog.inert || host) return
    dialog.inert = true
    problem.textContent = ""
    try {
      if (room) await service.TavernDeleteChat(cardID, room.id)
      else await service.TavernDeleteCharacter(cardID)
    } catch (e) {
      problem.textContent = tavernError(e)
      dialog.inert = false
      return
    }
    if (!dialog.open) return
    dialog.close()
    await refresh(shelf => {
      const current = shelf.find(c => c.card.id === cardID)
      return room ? !current?.chats?.some(s => s.id === room.id) : !current
    })
  }
  dialog.showModal()
  cancel.focus()
}
