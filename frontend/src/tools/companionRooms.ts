import { Companion } from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { el, errorText, modal } from "../ui"
import { action, row } from "./common"
import { failure, formatTime, store, type Version } from "./companionMemory"

interface Room {
  id: string
  title: string
  updatedAt: number
  running: boolean
}

function reason(error: unknown, creating = false) {
  const code = errorText(error)
  if (code.includes("companion/full-unavailable")) return tr("请直连支持完整伙伴预设的主机。")
  if (code.includes("companion/phone-bound")) return tr("这段对话使用手机记忆，请在原设备上继续。")
  if (code.includes("companion/wrong-session")) return tr("主机未确认这是伙伴对话。请重新打开列表。")
  return failure(error, creating)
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
      message.textContent = reason(error, !id)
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
      message.textContent = reason(error)
    },
  )
  return dialog
}
