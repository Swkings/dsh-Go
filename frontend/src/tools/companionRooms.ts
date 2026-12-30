import { Companion } from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { roomProblem } from "../roomProblem"
import { el, modal } from "../ui"
import { action, row } from "./common"
import { failure, formatTime, store, type Version } from "./companionMemory"

interface Room {
  id: string
  title: string
  updatedAt: number
  running: boolean
}

export function companionRooms(snapshot: Version, open: (id: string) => void) {
  const dialog = modal(tr("伙伴对话"))
  const message = el("p", "muted", tr("正在加载…"))
  message.setAttribute("role", "status")
  const list = el("div", "tool-list")
  dialog.append(message, list)
  dialog.showModal()
  const identity = store(snapshot)
  const query = Companion("rooms", identity)
  dialog.addEventListener("close", () => void query.cancel(), { once: true })

  async function enter(id?: string) {
    if (!dialog.open || list.inert) return
    list.inert = true
    message.textContent = tr("正在打开会话…")
    try {
      const result = id
        ? await Companion("openRoom", { ...identity, sessionId: id })
        : await Companion("createRoom", identity)
      if (!dialog.open) return
      dialog.close()
      open(result.sessionId)
    } catch (error) {
      message.textContent = roomProblem(error) ?? failure(error, !id)
      list.inert = false
    }
  }

  void query.then(
    ({ rooms }: { rooms: Room[] }) => {
      if (!dialog.open) return
      message.textContent = tr("伙伴可使用主机记忆和工具。打开对话不会发送消息。")
      list.append(row(action(tr("新建对话"), () => enter(), "primary")))
      for (const room of rooms) {
        const title = maskSecrets(room.title) || tr("未命名对话")
        const status = room.running ? tr("进行中") + " · " : ""
        list.append(
          row(
            action(title, () => enter(room.id)),
            el("small", "muted", status + formatTime(room.updatedAt)),
          ),
        )
      }
    },
    error => {
      message.textContent = roomProblem(error) ?? failure(error)
    },
  )
  return dialog
}
