import {
  ResolveHomeShortcut,
  UpdateHomeShortcuts,
} from "../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { api } from "./api"
import type { Chat } from "./chat"
import { tr } from "./i18n"
import type { SessionList } from "./sessions"
import { notify } from "./ui"

declare global {
  interface Window {
    dshHomeShortcut?: string
  }
}

interface Target {
  limit: number
  chat: Chat
  history: SessionList
  busy(): boolean
  organized(): boolean
  connectPage(): void
  openSession(id: string): void
  cancelStartup(): void
}

export function watchHomeShortcuts(target: Target) {
  let connection: Promise<string> | undefined
  let ticket = 0
  let listed = false
  let published = ""
  let updates = Promise.resolve()
  const afterDialog = () => queueMicrotask(resume)

  function cancel() {
    ticket++
    delete window.dshHomeShortcut
  }

  function bind(connected: boolean) {
    if (connection) cancel()
    listed = false
    published = ""
    connection = connected ? api.promptConnection().catch(() => "") : undefined
    return connection
  }

  // Loading and failed lists leave the last successful Home Screen items alone.
  function publish(sessionsChanged = false) {
    if (sessionsChanged) listed = true
    const source = connection
    if (!source || !listed || !target.organized()) return
    void resume()
    // Workspace and archive frames can change together. Serialize writes and
    // read the latest visible rows so an older refresh cannot win.
    updates = updates.then(async () => {
      const generation = await source
      if (!generation || source !== connection || !target.organized()) return
      const recent = target.history.recentChats(target.limit)
      const snapshot = JSON.stringify(recent)
      if (snapshot === published) return
      try {
        await UpdateHomeShortcuts(generation, recent)
        if (source === connection) published = snapshot
      } catch {
        if (source === connection) notify(tr("操作未完成，请刷新后重试。"))
      }
    })
  }

  async function resume() {
    const action = window.dshHomeShortcut
    if (!action || document.hidden || target.busy()) return
    const dialog = document.querySelector("dialog[open]")
    if (dialog) {
      dialog.addEventListener("close", afterDialog, { once: true })
      return
    }
    if (!connection) {
      target.connectPage()
      return
    }
    if (action.startsWith("chat.") && (!listed || !target.organized())) return
    delete window.dshHomeShortcut
    const tap = ticket
    const current = () =>
      tap === ticket && !target.busy() && !document.hidden && !document.querySelector("dialog[open]")
    if (target.chat.calling) return notify(tr("语音服务繁忙。"))
    let id = ""
    if (action.startsWith("chat.")) {
      const owner = await connection
      if (!current()) return
      try {
        if (owner) id = await ResolveHomeShortcut(owner, action.slice(5))
      } catch {
        if (current()) notify(tr("操作未完成，请刷新后重试。"))
        return
      }
      if (!current()) return
      if (!id || !target.history.canRestore(id)) return notify(tr("主机上找不到此对话，请刷新列表。"))
    } else if (action === "voice") {
      await target.chat.draftsReady
    } else if (action !== "new") return
    if (!current() || target.chat.calling) return
    target.openSession(id)
    if (action === "voice") target.chat.openVoiceInput()
  }

  function receive() {
    if (!window.dshHomeShortcut) return
    target.cancelStartup()
    ticket++
    void resume()
  }

  window.addEventListener("dsh:home-shortcut", receive)
  document.addEventListener("visibilitychange", () => {
    if (document.hidden) cancel()
    else {
      void resume()
      publish()
    }
  })
  receive()
  return { bind, publish, cancel, resume }
}
