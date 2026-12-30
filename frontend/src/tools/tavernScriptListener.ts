import * as service from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { Chat, ScriptResult } from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { tr } from "../i18n"
import { requestID } from "../requestID"
import { button, el, notify } from "../ui"
import { row } from "./common"
import { tavernError } from "./tavernError"
import type { ScriptGroup } from "./tavernScriptGroup"

type PreviewItem = { title: string; result: ScriptResult; error?: string; skipped?: boolean }
export type ScriptPreview = ScriptResult | PreviewItem[]

type Owner = {
  id: string
  chat: Chat
  title: string
  titles?: string[]
  automatic: boolean
  pending?: ReturnType<typeof service.TavernListenScript | typeof service.TavernListenScripts>
}

async function invoke(
  owner: Owner,
  card: string,
  chat: Chat,
  digest: string | string[],
  reply: string,
  sent: string,
  resume: boolean,
) {
  const pending = Array.isArray(digest)
    ? service.TavernListenScripts(card, chat.id, digest, owner.id, reply, sent, resume)
    : service.TavernListenScript(card, chat.id, digest, owner.id, reply, sent, resume)
  owner.pending = pending
  const next = await pending
  owner.pending = undefined
  if (!("results" in next)) return next
  const items = next.results!
  const results = items.map((item, i) => ({
    title: owner.titles![i],
    result: item.result,
    error: item.error,
    skipped: item.skipped,
  }))
  owner.titles = results.filter((_, i) => items[i].retained).map(item => item.title)
  owner.title = owner.titles.join(" · ")
  return { result: results, retained: !!owner.titles.length, chat: next.chat }
}

export function scriptListener(
  updated: (previous: Chat, next: Chat) => void,
  preview: (value: ScriptPreview) => void,
) {
  const end = button(tr("结束监听"), undefined, "tavern-listener-stop")
  const inspect = button(tr("查看上次结果"), undefined, "tavern-listener-result")
  const status = el("small", "muted")
  status.setAttribute("role", "status")
  const banner = row(status, inspect, end)
  banner.classList.add("tavern-listener")
  const lifetime = new AbortController()
  let active: Owner | undefined
  let last: Chat | undefined

  function clear() {
    active = undefined
    last = undefined
    inspect.hidden = true
    inspect.onclick = null
    end.textContent = tr("结束监听")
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
    if (last && last !== chat) clear()
    if (!active || chat === active.chat) return
    if (active.automatic || !chat || chat.id !== active.chat.id || !continuation(active, chat)) return stop()
    active.chat = chat
  }

  function continuation(owner: Owner, chat: Chat) {
    return owner.titles ? chat.scriptContinuations : chat.scriptContinuation
  }

  function retained(owner: Owner) {
    status.textContent = owner.automatic
      ? tr("自动监听中 · {0}", owner.title)
      : tr("已保留监听 · {0}", owner.title)
    banner.hidden = false
  }

  // Only fresh writes carry a one-use receipt and a host-verified continuation.
  // Rendering a saved chat or reopening the tool never dispatches an event.
  async function deliver(card: string, previous: Chat, chat: Chat) {
    const owner = active
    if (!owner?.automatic || owner.chat !== previous || owner.pending) return chat
    const { scriptReply, scriptSent } = chat
    const scriptContinuation = continuation(owner, chat)
    if (document.hidden || chat.id !== previous.id || !scriptContinuation || !!scriptReply === !!scriptSent) {
      stop()
      return chat
    }
    delete chat.scriptReply
    delete chat.scriptSent
    try {
      const next = await invoke(owner, card, chat, scriptContinuation, scriptReply ?? "", scriptSent ?? "", true)
      if (active !== owner || document.hidden) return chat
      owner.chat = next.chat ?? chat
      if (next.retained) retained(owner)
      else {
        active = undefined
        last = owner.chat
        status.textContent = tr("没有后续消息监听，已释放脚本。")
        end.textContent = tr("关闭")
      }
      inspect.hidden = false
      inspect.onclick = () => preview(next.result)
      if (Array.isArray(next.result) && next.result.some(item => item.error)) notify(tr("部分脚本未完成，请查看结果。"))
      return owner.chat
    } catch (error) {
      if (active === owner) {
        stop()
        notify(tavernError(error))
      }
      // The original message is already committed independently of the script.
      return chat
    }
  }

  function review(
    dialog: HTMLDialogElement,
    card: string,
    chat: Chat,
    digest: string,
    title: string,
    sent: boolean,
    confirm: HTMLButtonElement,
    group?: ScriptGroup,
  ) {
    const previous = active?.chat === chat && (group ? group.resume : chat.scriptContinuation === digest)
      ? active
      : undefined
    const keep = el("input", "tavern-listener-keep")
    keep.type = "checkbox"
    keep.checked = !!group?.resume
    const option = el("label", "tool-row")
    option.append(keep, el("span", "", previous ? tr("沿用上次监听") : tr("处理后保留监听")))
    const automatic = el("input", "tavern-listener-auto")
    automatic.type = "checkbox"
    const consent = el("label", "tool-row")
    consent.append(automatic, el("span", "", tr("本次在前台时自动处理后续消息")))
    const note = el("p")
    const detail = el("small", "muted")
    const event = sent ? "MESSAGE_SENT" : "MESSAGE_RECEIVED"
    const fresh = group
      ? tr(
          "按列表顺序处理一次 {0}。后续脚本可读取先前成功写入的变量。单个脚本失败不影响其他脚本，不能重试。",
          event,
        )
      : sent
        ? tr("执行脚本和就绪回调后，将触发一次 MESSAGE_SENT。此消息仅可交给一个脚本，失败后也不能重试。")
        : tr("执行脚本和就绪回调后，将触发一次 MESSAGE_RECEIVED。此回复仅可交给一个脚本，失败后也不能重试。")
    function explain() {
      consent.hidden = !keep.checked
      if (!keep.checked) automatic.checked = false
      confirm.textContent = automatic.checked ? tr("允许并开启自动监听") : tr("允许并运行一次")
      note.textContent =
        previous && keep.checked
          ? tr(
              "仅触发一次已保留的 {0} 监听，不重复运行脚本正文和就绪回调。失败后不能重试。",
              event,
            )
          : fresh
      detail.textContent = automatic.checked
        ? tr(
            "此版本将自动读取本分支后续可见消息原文并可写入局部变量，可能影响后续提示词。不会自动填入草稿或发送。结束监听、切换分支或进入后台后停止。",
          )
        : keep.checked
          ? tr(
              "脚本状态可能保留先前读取的消息。每条新消息仍需确认。跳过一轮、切换分支或离开页面后释放监听，已保存的局部变量会保留。",
            )
          : active
            ? tr("从头运行脚本会结束已保留的监听。")
            : ""
      detail.hidden = !detail.textContent
    }
    keep.onchange = explain
    automatic.onchange = explain
    explain()

    async function run(receipt: string) {
      if (!dialog.open || document.hidden || lifetime.signal.aborted || (previous && active !== previous))
        throw new Error("tavern/script-stale")
      const resume = !!previous && keep.checked
      if (!resume) stop()
      const id = resume ? previous.id : requestID()
      const titles = group?.choices.map(c => c.source + " · " + c.title)
      const owner: Owner = { id, chat, title: titles?.join(" · ") ?? title, titles, automatic: automatic.checked }
      active = owner
      const cancel = () => {
        if (active === owner) stop()
      }
      dialog.addEventListener("close", cancel)
      try {
        const selection = group ? group.choices.map(c => c.script.digest) : digest
        const next = await invoke(owner, card, chat, selection, sent ? "" : receipt, sent ? receipt : "", resume)
        if (active !== owner || !dialog.open || document.hidden) throw new Error("tavern/script-stale")
        if (!keep.checked) stop()
        else if (next.retained) {
          owner.chat = next.chat ?? chat
          retained(owner)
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
    return { option, consent, automatic, note, detail, keep, run }
  }
  return {
    banner,
    deliver,
    continuations: (chat: Chat) => active?.chat === chat && active.titles ? chat.scriptContinuations : undefined,
    review,
    stop,
    sync,
    dispose() {
      lifetime.abort()
      stop()
    },
  }
}
