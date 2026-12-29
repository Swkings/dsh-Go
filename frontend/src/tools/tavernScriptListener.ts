import * as service from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { Chat } from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { tr } from "../i18n"
import { requestID } from "../requestID"
import { button, el, notify } from "../ui"
import { row } from "./common"
import { tavernError } from "./tavernError"

type Owner = { id: string; chat: Chat; pending?: ReturnType<typeof service.TavernListenScript> }

export function scriptListener(updated: (previous: Chat, next: Chat) => void) {
  const end = button(tr("结束监听"), undefined, "tavern-listener-stop")
  const status = el("small", "muted")
  status.setAttribute("role", "status")
  const banner = row(status, end)
  banner.classList.add("tavern-listener")
  const lifetime = new AbortController()
  let active: Owner | undefined

  function clear() {
    active = undefined
    banner.hidden = true
    status.textContent = ""
  }
  const release = (id: string) => service.TavernCloseScriptListener(id).catch(e => notify(tavernError(e)))
  function stop() {
    if (active) {
      void active.pending?.cancel?.()
      void release(active.id)
    }
    clear()
  }
  clear()
  end.onclick = stop
  window.addEventListener("pagehide", stop, { signal: lifetime.signal })
  document.addEventListener(
    "visibilitychange",
    () => {
      if (document.hidden) stop()
    },
    { signal: lifetime.signal },
  )

  function sync(chat?: Chat) {
    if (!active || chat === active.chat) return
    if (!chat?.scriptContinuation || chat.id !== active.chat.id) return stop()
    active.chat = chat
  }

  function review(dialog: HTMLDialogElement, card: string, chat: Chat, digest: string, title: string, sent: boolean) {
    const previous = active?.chat === chat && chat.scriptContinuation === digest ? active : undefined
    const keep = el("input", "tavern-listener-keep")
    keep.type = "checkbox"
    const option = el("label", "tool-row")
    option.append(keep, el("span", "", previous ? tr("沿用上次监听") : tr("处理后保留监听")))
    const note = el("p")
    const detail = el("small", "muted")
    const fresh = sent
      ? tr("执行脚本和就绪回调后，将触发一次 MESSAGE_SENT。此消息仅可交给一个脚本，失败后也不能重试。")
      : tr("执行脚本和就绪回调后，将触发一次 MESSAGE_RECEIVED。此回复仅可交给一个脚本，失败后也不能重试。")
    function explain() {
      note.textContent =
        previous && keep.checked
          ? tr(
              "仅触发一次已保留的 {0} 监听，不重复运行脚本正文和就绪回调。失败后不能重试。",
              sent ? "MESSAGE_SENT" : "MESSAGE_RECEIVED",
            )
          : fresh
      detail.textContent = keep.checked
        ? tr(
            "脚本状态可能保留先前读取的消息。每条新消息仍需确认。跳过一轮、切换分支或离开页面后释放监听，已保存的局部变量会保留。",
          )
        : active
          ? tr("从头运行脚本会结束已保留的监听。")
          : ""
      detail.hidden = !detail.textContent
    }
    keep.onchange = explain
    explain()

    async function run(receipt: string) {
      if (!dialog.open || document.hidden || lifetime.signal.aborted || (previous && active !== previous))
        throw new Error("tavern/script-stale")
      if (!previous) stop()
      const id = previous?.id ?? requestID()
      const owner: Owner = { id, chat }
      active = owner
      const cancel = () => {
        if (active === owner) stop()
      }
      dialog.addEventListener("close", cancel)
      try {
        owner.pending = service.TavernListenScript(
          card,
          chat.id,
          digest,
          id,
          sent ? "" : receipt,
          sent ? receipt : "",
          !!previous,
        )
        const next = await owner.pending
        owner.pending = undefined
        if (active !== owner || !dialog.open || document.hidden) throw new Error("tavern/script-stale")
        if (next.retained) {
          owner.chat = next.chat ?? chat
          status.textContent = tr("已保留监听 · {0}", title)
          banner.hidden = false
        } else clear()
        if (next.chat) updated(chat, next.chat)
        return next
      } catch (error) {
        // A delayed startup may finish after the close reached the host.
        if (active === owner) clear()
        void release(id)
        throw error
      } finally {
        dialog.removeEventListener("close", cancel)
      }
    }
    return { option, note, detail, keep, run }
  }
  return {
    banner,
    review,
    stop,
    sync,
    dispose() {
      lifetime.abort()
      stop()
    },
  }
}
