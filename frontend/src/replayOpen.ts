import { Events } from "@wailsio/runtime"
import { DiscardOpenedProfile } from "../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { api } from "./api"
import { tr } from "./i18n"
import { mountProfile } from "./tools/profile"
import { mountReplay } from "./tools/replay"
import { button, el, modal, notify } from "./ui"

function openError(error: unknown) {
  const code = error instanceof Error ? error.message : String(error)
  if (code === "dsh/disconnected" || code === "profile/stale")
    return tr("这是主机设置文件。请连接目标主机后重新打开。")
  if (code === "share/too-large") return tr("文件内容超过大小限制。")
  if (code === "share/newer") return tr("请更新应用后再打开此文件。")
  return tr("无法读取此文件。请选择有效的 .dshgo 对话回放或主机设置文件。")
}

// A system file open is independent of the connected host and the active
// conversation. Keep both a partially edited form and the current route intact.
export function watchReplayOpen(
  busy: () => boolean,
  target: () => { host: string; generation: number } | undefined,
) {
  let check = 0
  let pending = ""
  let review: { id: string; dialog: HTMLDialogElement; generation?: number } | undefined
  const afterDialog = () => queueMicrotask(show)

  function show() {
    if (review?.generation !== undefined && review.generation !== target()?.generation) review.dialog.close()
    if (!pending || busy() || document.hidden) return
    const other = document.querySelector("dialog[open]")
    if (other) {
      other.addEventListener("close", afterDialog, { once: true })
      return
    }
    const id = pending
    pending = ""
    const dialog = modal(tr("打开 .dshgo 文件"))
    review = { id, dialog }
    const body = el("section")
    const actions = el("div", "tool-row")
    const cancel = button(tr("取消"))
    const open = button(tr("打开 .dshgo 文件"), undefined, "primary")
    actions.append(cancel, open)
    body.append(
      el("p", "", tr("在本机读取此文件？对话可直接回放。主机设置需另行预览和确认。不会上传文件或发送消息。")),
      actions,
    )
    dialog.append(body)
    let decided = false
    let profile = false
    let stop: (() => void) | undefined
    dialog.addEventListener("close", () => {
      stop?.()
      if (profile) void DiscardOpenedProfile(id).catch(() => {})
      if (review?.dialog === dialog) review = undefined
      if (!decided) void api.resolveReplay(id, false).catch(() => {})
    })
    cancel.onclick = () => dialog.close()
    open.onclick = async () => {
      if (decided || review?.dialog !== dialog || !dialog.open || document.hidden) return
      decided = true
      body.textContent = tr("正在读取分享内容…")
      const owner = target()
      try {
        const file = await api.resolveReplay(id, true)
        if (!dialog.open || review?.dialog !== dialog) {
          if (file?.profile) void DiscardOpenedProfile(id).catch(() => {})
          return
        }
        if (file?.profile) {
          if (!owner || owner.generation !== target()?.generation || busy()) {
            void DiscardOpenedProfile(id).catch(() => {})
            body.textContent = tr("这是主机设置文件。请连接目标主机后重新打开。")
            return
          }
          review.generation = owner.generation
          profile = true
          body.replaceChildren()
          stop = mountProfile(body, owner.host, id)
        } else if (file?.replay) {
          stop = mountReplay(body, file.replay)
        }
      } catch (error) {
        if (!dialog.open || review?.dialog !== dialog) return
        body.textContent = openError(error)
      } finally {
        if (!profile && review?.dialog === dialog) review = undefined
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
      if (turn === check) notify(openError(error))
    }
  }

  // Subscribe first: a warm arrival can race the cold-start lookup.
  Events.On("mobile:replay", refresh)
  document.addEventListener("visibilitychange", show)
  void refresh()
  return show
}
