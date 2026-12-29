import { Events } from "@wailsio/runtime"
import { api } from "./api"
import { tr } from "./i18n"
import { replayError } from "./replayReview"
import { mountReplay } from "./tools/replay"
import { button, el, modal, notify } from "./ui"

// A system file open is independent of the connected host and the active
// conversation. Keep both a partially edited form and the current route intact.
export function watchReplayOpen(busy: () => boolean) {
  let check = 0
  let pending = ""
  let review: { id: string; dialog: HTMLDialogElement } | undefined
  const afterDialog = () => queueMicrotask(show)

  function show() {
    if (!pending || busy() || document.hidden) return
    const other = document.querySelector("dialog[open]")
    if (other) {
      other.addEventListener("close", afterDialog, { once: true })
      return
    }
    const id = pending
    pending = ""
    const dialog = modal(tr("打开回放文件"))
    review = { id, dialog }
    const body = el("section")
    const actions = el("div", "tool-row")
    const cancel = button(tr("取消"))
    const open = button(tr("打开回放文件"), undefined, "primary")
    actions.append(cancel, open)
    body.append(
      el("p", "", tr("在本机读取并显示这个 .dshgo 对话回放？不会导入设置、上传文件或发送消息。")),
      actions,
    )
    dialog.append(body)
    let decided = false
    let stop: (() => void) | undefined
    dialog.addEventListener("close", () => {
      stop?.()
      if (review?.dialog === dialog) review = undefined
      if (!decided) void api.resolveReplay(id, false).catch(() => {})
    })
    cancel.onclick = () => dialog.close()
    open.onclick = async () => {
      if (decided || review?.dialog !== dialog || !dialog.open || document.hidden) return
      decided = true
      body.textContent = tr("正在读取分享内容…")
      try {
        const replay = await api.resolveReplay(id, true)
        if (dialog.open && review?.dialog === dialog && replay) stop = mountReplay(body, replay)
      } catch (error) {
        if (dialog.open && review?.dialog === dialog) body.textContent = replayError(error)
      } finally {
        if (review?.dialog === dialog) review = undefined
      }
    }
    dialog.showModal()
  }

  async function refresh() {
    const turn = ++check
    try {
      const id = await api.pendingReplay()
      if (turn !== check || id === review?.id) return
      review?.dialog.close()
      pending = id
      show()
    } catch (error) {
      if (turn === check) notify(replayError(error))
    }
  }

  // Subscribe first: a warm arrival can race the cold-start lookup.
  Events.On("mobile:replay", refresh)
  document.addEventListener("visibilitychange", show)
  void refresh()
  return show
}
