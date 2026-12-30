import { Events } from "@wailsio/runtime"
import { Bell, X } from "lucide"
import {
  CloseChatBanner,
  ResolveChatAlert,
  SyncChatAlerts,
  TakeChatAlertClick,
} from "../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { readChatAlertPrefs } from "./chatAlertSettings"
import { tr, translatedLabels } from "./i18n"
import { button, el, iconButton, modal, notify } from "./ui"
import "./chatAlerts.css"

const labels = translatedLabels({
  approval: "等你确认",
  question: "向你提问",
  completed: "一轮完成",
  stopped: "已停止",
  failed: "回合失败",
})

interface Target {
  viewed(): string
  busy(): boolean
  inTool(): boolean
  cancelStartup(): void
  openSession(id: string): void
}

function confirmLeave() {
  const dialog = modal(tr("打开对话"))
  const open = button(tr("打开对话"), undefined, "primary")
  open.onclick = () => dialog.close("open")
  dialog.append(el("p", "", tr("离开当前页面前，请先保存修改。")), open)
  dialog.showModal()
  return new Promise<boolean>(done => {
    dialog.addEventListener("close", () => done(dialog.returnValue === "open"), { once: true })
  })
}

export function watchChatAlerts(target: Target) {
  let source: Promise<string> | undefined
  let connection = ""
  let sync = Promise.resolve()
  let tap = 0
  let pending = ""
  let inactive = false
  const queue = new Map<string, string>()
  let timer: number | undefined
  const panel = el("aside", "chat-alert")
  panel.setAttribute("aria-live", "polite")
  panel.hidden = true
  document.body.append(panel)

  function render() {
    clearTimeout(timer)
    const entry = queue.entries().next().value
    panel.hidden = !entry || document.hidden
    if (!entry || panel.hidden) return
    const [key, kind] = entry
    const open = button(labels[kind], Bell)
    open.append(el("small", "", tr("打开对话")))
    const close = iconButton(tr("关闭"), X)
    const dismiss = () => {
      queue.delete(key)
      const owner = source
      void CloseChatBanner(connection, key).catch(() => {
        if (owner === source) notify(tr("操作未完成，请刷新后重试。"))
      })
      render()
    }
    close.onclick = dismiss
    open.onclick = () => {
      dismiss()
      select(key)
    }
    panel.replaceChildren(open, close)
    timer = window.setTimeout(dismiss, 6500)
  }

  function changed() {
    const owner = source
    if (!owner) return
    const visible = !document.hidden
    const session = visible ? target.viewed() : ""
    const prefs = { ...readChatAlertPrefs(), inactive }
    // Preserve transition order even if the WebView resumes before the
    // background call returns. A replaced Host has a different promise.
    sync = sync
      .then(async () => {
        const id = await owner
        if (owner !== source || !id) return
        connection = id
        await SyncChatAlerts(id, visible, session, prefs)
      })
      .catch(() => {
        if (owner === source && !document.hidden) notify(tr("未能投递对话通知，请检查通知设置和主机连接。"))
      })
  }

  function bind(next?: Promise<string>) {
    if (source) cancel()
    source = next
    connection = ""
    queue.clear()
    render()
    sync = Promise.resolve()
    changed()
  }

  function cancel() {
    tap++
    pending = ""
  }

  function select(key: string) {
    cancel()
    pending = key
    target.cancelStartup()
    void resume()
  }

  const afterDialog = () => queueMicrotask(() => void resume())
  async function resume() {
    if (!source || !pending || target.busy() || document.hidden) return
    const dialog = document.querySelector("dialog[open]")
    if (dialog) {
      dialog.addEventListener("close", afterDialog, { once: true })
      return
    }
    const sequence = tap
    const key = pending
    pending = ""
    await sync
    if (sequence !== tap || !connection || !readChatAlertPrefs().enabled) return
    try {
      const id = await ResolveChatAlert(connection, key)
      if (sequence !== tap || target.busy() || !readChatAlertPrefs().enabled) return
      if (!id) return notify(tr("主机上找不到此对话，请刷新列表。"))
      if (document.hidden || document.querySelector("dialog[open]")) {
        pending = key
        afterDialog()
        return
      }
      if (target.inTool() && !(await confirmLeave())) return
      if (sequence === tap && !target.busy() && !document.hidden && readChatAlertPrefs().enabled)
        target.openSession(id)
    } catch {
      if (sequence === tap) notify(tr("主机上找不到此对话，请刷新列表。"))
    }
  }

  Events.On("chat:alert", ({ data }) => {
    if (!connection || data?.connection !== connection) return
    const { kind, key } = data
    if (kind === "unavailable") return notify(tr("未能投递对话通知，请检查通知设置和主机连接。"))
    const first = queue.keys().next().value
    if (kind === "reset") queue.clear()
    else if (kind === "gone") queue.delete(key)
    else if (labels[kind]) queue.set(key, kind)
    if (first !== queue.keys().next().value) render()
  })
  async function take() {
    const sequence = tap
    try {
      const key = await TakeChatAlertClick()
      if (key && tap === sequence) select(key)
    } catch {
      if (sequence === tap) notify(tr("操作未完成，请刷新后重试。"))
    }
  }
  Events.On("chat:alert-click", take)
  document.addEventListener("dsh:alert-prefs", changed)
  document.addEventListener("dsh:language", render)
  window.addEventListener("blur", () => {
    if (!document.hidden) {
      inactive = true
      changed()
    }
  })
  window.addEventListener("focus", () => {
    if (inactive) {
      inactive = false
      changed()
    }
  })
  document.addEventListener("visibilitychange", () => {
    inactive = false
    changed()
    if (document.hidden) {
      queue.clear()
      render()
    } else void resume()
  })
  void take()
  return { bind, changed, resume, cancel }
}
