import { Events } from "@wailsio/runtime"
import type { Channel } from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { TavernImpersonate } from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { requestID } from "../requestID"
import { tr } from "../i18n"
import { el } from "../ui"
import { field, row } from "./common"
import { tavernAction as action, tavernError } from "./tavernError"

export function confirmDeletion(dialog: HTMLDialogElement, subtree: boolean, remove: () => Promise<void>) {
  const problem = el("p", "problem")
  const cancel = action(tr("取消"), () => dialog.close())
  const confirm = action(
    tr("删除"),
    async () => {
      dialog.inert = true
      try {
        await remove()
        dialog.close()
      } catch (e) {
        problem.textContent = tavernError(e)
      } finally {
        dialog.inert = false
      }
    },
    "danger",
  )
  dialog.oncancel = e => {
    if (dialog.inert) e.preventDefault()
  }
  dialog.append(
    el(
      "p",
      "",
      subtree
        ? tr("这条消息和后续所有分支都会移除。退出应用前可撤销。")
        : tr("仅删除这条消息，保留后续分支。此操作无法撤销。"),
    ),
    el("small", "muted", tr("初始记录仍保留原始内容。")),
    problem,
    row(cancel, confirm),
  )
  dialog.showModal()
  cancel.focus()
}

export function writeNarration(
  dialog: HTMLDialogElement,
  text: string,
  save: (text: string, name: string | null) => Promise<void>,
) {
  const speaker = field(tr("旁白署名（可选）"))
  const body = el("textarea")
  body.setAttribute("aria-label", tr("旁白内容"))
  body.value = text
  const problem = el("p", "problem")
  const submit = action(
    tr("插入旁白"),
    async () => {
      if (!body.value.trim()) {
        body.focus()
        return
      }
      dialog.inert = true
      try {
        await save(body.value, speaker.value.trim() || null)
        dialog.close()
      } catch (e) {
        problem.textContent = tavernError(e)
      } finally {
        dialog.inert = false
      }
    },
    "primary",
  )
  dialog.classList.add("tavern-editor")
  dialog.append(speaker, body, problem, submit)
  dialog.oncancel = e => {
    if (dialog.inert) e.preventDefault()
  }
  dialog.showModal()
  body.focus()
}

export async function proposeLine(
  dialog: HTMLDialogElement,
  cardID: string,
  id: string,
  channel: Channel,
  draft: HTMLTextAreaElement,
) {
  const output = el("textarea")
  output.readOnly = true
  output.setAttribute("aria-label", tr("代写草稿"))
  const status = el("p", "muted", tr("正在生成…"))
  const stop = action(tr("停止生成"), () => dialog.close())
  const use = action(
    draft.value ? tr("替换输入框内容") : tr("填入输入框"),
    () => {
      draft.value = output.value
      dialog.close()
      draft.focus()
    },
    "primary",
  )
  use.disabled = true
  dialog.classList.add("tavern-editor")
  dialog.append(output, status, row(stop, use))
  dialog.showModal()
  const request = requestID()
  const off = Events.On("tavern:" + request, ({ data }) => {
    output.value += String(data)
    output.scrollTop = output.scrollHeight
  })
  const call = TavernImpersonate(cardID, id, request, channel)
  const cancel = () => void call.cancel()
  dialog.addEventListener("close", cancel, { once: true })
  try {
    const result = await call
    if (!dialog.open) return
    output.value = result
    output.readOnly = false
    status.textContent = tr("草稿尚未发送。")
    use.disabled = false
  } catch (err) {
    if (dialog.open) {
      status.className = "problem"
      status.textContent = tavernError(err)
    }
  } finally {
    dialog.removeEventListener("close", cancel)
    stop.hidden = true
    off()
  }
}
