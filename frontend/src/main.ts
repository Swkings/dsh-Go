import { languageSwitch } from "./language"
import { applyLanguage, tr } from "./i18n"
import "./base.css"
import "./shell.css"
import "./chat.css"
import { Events, System } from "@wailsio/runtime"
import { RefreshCw, Unplug } from "lucide"
import { SetNativeLabels } from "../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { api } from "./api"
import { watchHomeShortcuts } from "./homeShortcuts"
import { watchChatAlerts } from "./chatAlerts"
import { watchReplayOpen } from "./replayOpen"
import { AutoResume } from "./autoResume"
import { Chat } from "./chat"
import { preparePetComputer, showPetComputer, type PetComputer } from "./petComputer"
import { connectPage } from "./connect"
import { Navigation } from "./navigation"
import { WorkspaceFeed } from "./workspaceFeed"
import { SessionList } from "./sessions"
import { StartupSession } from "./startupSession"
import { SessionArchive } from "./sessionArchive"
import { ReplyStore } from "./replyStore"
import type { ToolContext } from "./shell"
import { tools } from "./tools/index"
import { MobileStop } from "./tools/mobileStop"
import { pairProblem } from "./tools/pair"
import { exportSession } from "./tools/archive"
import { startWorkshop } from "./tools/workshop"
import { button, el, errorText, modal, notify } from "./ui"

declare global {
  interface Window {
    dshCompanionPending?: boolean
  }
}

await applyLanguage()
const mobile = System.IsMobile()
const ohos = import.meta.env.MODE === "ohos"
const main = el("main")
const app = document.getElementById("app")!
let host = ""
let localHost: "本机 DSH" | "手机 DSH" | undefined
let canChat = false
let generation = 0
let transport = ""
let connectedMobile = false
let mobileStop: MobileStop | undefined
let afterSwitch: (() => void) | undefined
let page = ""
let dispose: void | (() => void)
let toolPage: HTMLElement | undefined
let switching = false
let shortcuts: ReturnType<typeof watchHomeShortcuts> | undefined
let alerts: ReturnType<typeof watchChatAlerts> | undefined
let showReplay: ReturnType<typeof watchReplayOpen> | undefined

const startup = new StartupSession(id => {
  if (!switching && page === "chat" && !chat.sessionID && history.canRestore(id)) openSession(id)
})

const history = new SessionList(
  openSession,
  id => chat.remove(id),
  () => {
    chat.setReplyIndex(replies.index, history.sessionIDs)
    updateTitle()
    startup.sessionsReady()
    shortcuts?.publish(true)
  },
  (id, label, pending) => {
    chat.setWorkspace(id, label, pending)
    if (!pending && workspaces.loaded) {
      startup.workspaceReady()
      shortcuts?.publish()
    }
  },
  scope => {
    if (page !== "chat") open("chat")
    return chat.importDraft(scope)
  },
)
const workspaces = new WorkspaceFeed(
  (pinned, archived) => {
    history.organize(pinned, archived)
    shortcuts?.publish()
  },
  spaces => {
    history.workspace.setWorkspaces(spaces)
    if (workspaces.loaded) history.recent?.registry(spaces)
    else if (workspaces.error) history.recent?.registry(null)
  },
)
const replies = new ReplyStore(index => {
  history.setReplyIndex(index)
  chat.setReplyIndex(index, history.sessionIDs)
})
const recovery = new AutoResume(openSession, () => void history.refresh())
history.root.prepend(recovery.root)

function createNavigation() {
  return new Navigation(
    tools,
    history.root,
    open,
    () => openSession(""),
    () => history.focus(),
    mobile,
  )
}
let navigation = createNavigation()
const chat: Chat = new Chat(
  id => {
    history.select(id)
    alerts?.changed()
    updateTitle()
  },
  () => history.refresh(),
  count => navigation.setPending(count),
  name => {
    switch (name) {
      case "new":
        return openSession("")
      case "features":
        return navigation.allTools()
      case "model":
        return open("models", chat.sessionID)
      case "terminal":
        return open("terminal", chat.sessionID)
      case "export":
        if (!chat.sessionID) throw new Error(tr("请先创建会话"))
        if (transport) throw new Error(tr("当前连接不支持导出会话日志。"))
        return exportSession(chat.sessionID)
    }
  },
  history.newChatFolder,
)

function updateTitle() {
  if (page !== "chat") return
  const session = history.current
  navigation.setTitle(
    canChat ? session?.title || (chat.sessionID ? tr("未命名对话") : tr("新对话")) : tr("对话"),
    session?.cwd,
  )
}

function openSession(id: string) {
  startup.cancel()
  open("chat")
  if (!canChat) return
  // Choosing New Chat again also supersedes a pending archive restoration.
  if (!id && !chat.sessionID) history.select("")
  chat.open(id)
  if (id && !history.current) void history.refresh()
}

function confirmSwitch(peer?: PetComputer) {
  const dialog = modal(tr("切换主机？"))
  if (peer) showPetComputer(dialog, peer)
  const confirm = button(tr("切换主机"), undefined, "danger")
  confirm.onclick = () => dialog.close("discard")
  dialog.append(el("p", "", tr("切换后仅保留已安全保存的文字草稿。附件和临时配对的草稿会丢失。")), confirm)
  const choice = new Promise<boolean>(resolve => {
    dialog.addEventListener("close", () => resolve(dialog.returnValue === "discard"), { once: true })
  })
  dialog.showModal()
  return choice
}

type Connection = string | {
  name: string
  dsh: boolean
  transport?: string
  target?: string
  pairTarget?: string
}

const reconnect = button(tr("重连"), RefreshCw, "danger")
reconnect.hidden = true
function mountNavigation() {
  if (!mobile)
    void SetNativeLabels({
      open: tr("打开 DSH Go"),
      pair: tr("配对手机"),
      quit: tr("退出"),
      archive: tr("会话日志"),
      text: tr("纯文本"),
      replay: tr("对话回放文件"),
      workspaceUpload: tr("选择要上传到会话工作区的文件"),
      tavernBackup: tr("旧版酒馆备份"),
      tavernPreset: tr("酒馆预设"),
      tavernScript: tr("全局脚本库"),
      tavernPack: tr("玩法包"),
      book: tr("世界书"),
      card: tr("角色卡"),
      chat: tr("SillyTavern 对话"),
      importPack: tr("导入创意工坊作品"),
      exportPack: tr("导出创意工坊作品"),
    }).catch(error => notify(errorText(error)))
  navigation.header.append(languageSwitch(changeLanguage), reconnect)
  navigation.host.onclick = manageConnection
  main.prepend(navigation.header)
  app.replaceChildren(navigation.sidebar, navigation.shade, main)
  navigation.setHost(host, canChat, !reconnect.hidden)
}

function changeLanguage() {
  navigation.destroy()
  navigation.header.remove()
  navigation = createNavigation()
  if (localHost) host = tr(localHost)
  reconnect.lastChild!.textContent = tr("重连")
  mountNavigation()
  history.relabel()
  recovery.relabel()
  chat.relabel()
  open(page, undefined, true)
}

function monitor(
  disconnected: Promise<void>,
  reconnectHost: () => Promise<Connection>,
  problem = errorText,
) {
  const owner = generation
  const report = (error: unknown) => {
    if (owner === generation) notify(problem(error))
  }
  void disconnected
    .then(() => {
      if (owner !== generation) return
      chat.leaveForeground()
      recovery.reset(false)
      navigation.setHost(host, canChat, true)
      reconnect.hidden = false
      reconnect.onclick = () => {
        if (owner !== generation) return
        void switchConnection(reconnectHost, true).catch(report)
      }
    })
    .catch(report)
}

function showConnection(target: Connection, localMobile = false, resume = false) {
  generation++
  // Dialogs live outside the tool tree and may refer to the previous host.
  for (const dialog of document.querySelectorAll<HTMLDialogElement>("dialog[open]")) dialog.close()
  reconnect.hidden = true
  reconnect.onclick = null
  host = typeof target === "string" ? (localHost ? tr(localHost) : target) : target.name || tr("配对电脑")
  canChat = typeof target === "string" ? !!target : target.dsh
  transport = typeof target === "string" ? "" : target.transport || ""
  connectedMobile = localMobile
  const owner = generation
  mobileStop = localMobile
    ? new MobileStop(
        () => owner === generation,
        async () => {
          // A failed or cancelled host switch still owns the stopped engine.
          if (switching) await new Promise<void>(resolve => (afterSwitch = resolve))
          if (owner === generation) await switchConnection()
        },
      )
    : undefined
  const archive = canChat ? new SessionArchive(() => owner === generation && !switching) : undefined
  history.workspace.localMobile = localMobile
  const ownerConnection = archive?.connection
  shortcuts?.bind(ownerConnection)
  chat.bindConnection(ownerConnection)
  history.recent = chat.remoteWorkspace(canChat && !localHost)
  history.reset(canChat, archive)
  workspaces.reset(canChat, archive)
  recovery.reset(canChat)
  if (!resume) chat.reset()
  else if (canChat) chat.resume()
  alerts?.bind(ownerConnection)
  const selection = chat.bindDrafts(canChat, owner > 1 && !resume)
  if (owner === 1 && canChat && !resume) void startup.bind(app, selection, showReplay?.ready)
  else startup.cancel()
  replies.reset(canChat)
  chat.setCloud(!!transport)
  navigation.setHost(host, canChat)
  if (typeof target !== "string") {
    const { target: cloud, pairTarget } = target
    if (cloud) monitor(api.watchCloud(cloud), () => api.reconnectCloud(cloud))
    else if (pairTarget) monitor(api.watchPair(pairTarget), () => api.reconnectPair(pairTarget), pairProblem)
  }
  if (host && !canChat) {
    open("paired-agents")
    notify(tr("电脑上的 DSH 尚未启动，可使用远端 Agent 和蜂巢。启动 DSH 后请重新连接。"))
    return
  }
  const continueTool = page === "companion" || tools.find(tool => tool.id === page)?.requiresConnection
  open(resume || (host && continueTool) ? page : "chat")
}

async function switchConnection(connect?: () => Promise<Connection>, resume = false, peer?: PetComputer) {
  if (switching) throw new Error(tr("正在切换主机"))
  switching = true
  try {
    if (peer) {
      if (!(await confirmSwitch(peer))) return
    } else if (!resume && connect && host && chat.hasDrafts && !(await confirmSwitch())) {
      throw new Error(tr("已取消切换"))
    }
    chat.leaveForeground()
    history.suspendSearch()
    app.inert = true
    await Promise.all([chat.flushDrafts(), history.workspace.flush(), history.folders?.flush()])
    const next = connect ? await connect() : await api.disconnect().then(() => "")
    app.inert = false
    localHost = connect === api.connectLocal ? "本机 DSH" : connect === api.connectMobile ? "手机 DSH" : undefined
    showConnection(next, connect === api.connectMobile, resume)
  } finally {
    app.inert = false
    history.resumeSearch()
    switching = false
    afterSwitch?.()
    afterSwitch = undefined
    if (mobile) openCompanion()
    showReplay?.()
    void shortcuts?.resume()
    void alerts?.resume()
  }
}

// A card tap must wait for the current confirmation or editor. Its close
// handler may in turn open another modal or initiate a host switch.
const afterDialog = () => queueMicrotask(openCompanion)
function openCompanion() {
  if (!window.dshCompanionPending || switching) return
  startup.cancel()
  const dialog = document.querySelector("dialog[open]")
  if (dialog) {
    dialog.addEventListener("close", afterDialog, { once: true })
    return
  }
  window.dshCompanionPending = false
  if (page !== "companion") open("companion")
}

function open(id: string, sessionID?: string, relabel = false) {
  // Opening the manual connection page (pairing, SSH, cloud) is part of startup.
  if (canChat && !switching) {
    startup.cancel()
    shortcuts?.cancel()
    alerts?.cancel()
  }
  // Keep a partially entered launch link in the existing connection form.
  const connecting = mobile && id === "companion" && page === "chat" && !canChat &&
    toolPage?.querySelector<HTMLInputElement>(".connect-link input")?.value
  dispose?.()
  dispose = undefined
  if (!connecting) {
    toolPage?.remove()
    toolPage = undefined
  }
  page = id

  const owner = generation
  const context: ToolContext = {
    workspaces,
    workspacePicker: history.workspace,
    host,
    sessionID: id === "skills" ? (sessionID ?? chat.sessionID) : sessionID,
    selectedWorkspace: () => {
      const { root, pending } = history.workspace
      if (pending || switching || owner !== generation) return
      return { id: root.value, label: root.value ? root.selectedOptions[0].text : "" }
    },
    open,
    openSession,
    useSkill: (name, target, workspaceID) => {
      if (!canChat || owner !== generation || switching || page !== id) return
      if (workspaceID && !history.workspace.select(workspaceID))
        return notify(tr("目标工作区已移除，请重新选择。"))
      openSession(target)
      void chat.useSkill(name)
    },
    usePrompt: text => {
      if (!canChat || owner !== generation) return
      openSession("")
      void chat.usePrompt(text)
    },
    notify,
    connected: canChat,
    connectedMobile,
    mobileStop,
    connectedCloud: !!transport,
    connect: url => switchConnection(() => api.connect(url)),
    connectLocal: () => switchConnection(api.connectLocal),
    connectMobile: () => switchConnection(api.connectMobile),
    connectCloud: (id, fingerprint) => switchConnection(() => api.connectCloud(id, fingerprint)),
    cloudDisconnected: () => {
      if (owner === generation && transport) showConnection("")
    },
    connectSaved: (id, find) => switchConnection(() => api.connectSaved(id, find)),
    connectPair: (...args) => switchConnection(() => api.connectPair(...args)),
    connectSSH: (url, address, user, password, mode) =>
      switchConnection(() =>
        mode === "managed"
          ? api.connectManagedSSH(address, user, password)
          : api.connectSSH(url, address, user, password),
      ),
    disconnect: () => switchConnection(),
  }
  navigation.select(id, context)
  const tool = tools.find(candidate => candidate.id === id)
  chat.root.hidden = !canChat || !!tool
  if (chat.root.hidden) chat.leaveForeground()
  // openSession selects its target synchronously after opening the chat page.
  queueMicrotask(() => {
    history.setVisible(!chat.root.hidden && !document.hidden)
    alerts?.changed()
  })
  if (tool) navigation.setTitle(tool.label)
  else updateTitle()

  if (!chat.root.hidden) {
    navigation.header.querySelector(".page-title")!.after(chat.panels.button, chat.artifactsButton, chat.exportButton)
    chat.focus()
    return
  }
  chat.panels.button.remove()
  chat.exportButton.remove()
  chat.artifactsButton.remove()
  if (connecting) return
  if (!tool || (tool.requiresConnection && !canChat)) {
    toolPage = connectPage(
      context,
      mobile,
      tools.some(tool => tool.id === "mobile-engine"),
    )
    main.append(toolPage)
    return
  }
  toolPage = el("section", "tool-page")
  main.append(toolPage)
  dispose = tool.mount(toolPage, context, relabel)
}

function manageConnection() {
  if (!host) {
    open("chat")
    return
  }
  const dialog = modal(tr("当前主机"))
  const disconnect = button(tr("断开连接"), Unplug, "danger")
  disconnect.onclick = async () => {
    disconnect.disabled = true
    try {
      await switchConnection()
      dialog.close()
    } catch (e) {
      notify(errorText(e))
      disconnect.disabled = false
    }
  }
  dialog.append(
    el("strong", "", transport ? host + " · DSH Remote · " + transport.toUpperCase() : host),
    el("p", "", tr("断开后仅保留已安全保存的文字草稿，主机上的任务仍会运行。")),
    disconnect,
  )
  dialog.showModal()
}

document.addEventListener("visibilitychange", () => {
  history.setVisible(!chat.root.hidden && !document.hidden)
  if (document.hidden) {
    chat.hideDocument()
    void chat.flushDrafts()
  } else if (!switching) {
    chat.enterForeground()
    void chat.resumeDrafts()
  }
})
const android = mobile && !ohos && System.IsAndroid()
let latestPetTap = 0
if (mobile) {
  alerts = watchChatAlerts({
    viewed: () => chat.root.hidden ? "" : chat.sessionID,
    busy: () => switching,
    inTool: () => page !== "chat",
    cancelStartup: () => {
      latestPetTap++
      startup.cancel()
      shortcuts?.cancel()
    },
    openSession(id) {
      if (chat.calling) return notify(tr("语音服务繁忙。"))
      openSession(id)
    },
  })
}
if (android) {
  Events.On("pet:computer", async ({ data }) => {
    if (!canChat || switching) return
    startup.cancel()
    shortcuts?.cancel()
    alerts?.cancel()
    const owner = generation
    const tap = ++latestPetTap
    const current = () => owner === generation && tap === latestPetTap
    try {
      const peer = await preparePetComputer(data, current)
      if (peer && !switching && current()) await switchConnection(peer.connect, false, peer)
    } catch {
      if (current()) notify(tr("无法切换电脑，请在「配对电脑」中检查连接。"))
    }
  })
  Events.On("pet:open", async ({ data }) => {
    const { connection, sessionID } = data ?? {}
    if (!canChat || switching || typeof connection !== "string" || !connection) return
    if (typeof sessionID !== "string" || !sessionID.trim()) return
    startup.cancel()
    shortcuts?.cancel()
    alerts?.cancel()
    const owner = generation
    const tap = ++latestPetTap
    const current = () => owner === generation && tap === latestPetTap && !switching
    // Android can deliver the tap before the WebView resumes. A dialog's
    // close handler may change hosts or open another confirmation.
    while (current()) {
      const dialog = document.querySelector("dialog[open]")
      if (dialog || document.hidden) {
        await new Promise(resolve => {
          if (dialog) dialog.addEventListener("close", resolve, { once: true })
          else document.addEventListener("visibilitychange", resolve, { once: true })
        })
        continue
      }
      if ((await api.promptConnection().catch(() => "")) !== connection) return
      if (document.hidden || document.querySelector("dialog[open]")) continue
      if (current()) openSession(sessionID)
      return
    }
  })
}
if (mobile && !ohos) {
  shortcuts = watchHomeShortcuts({
    limit: android ? 3 : 2,
    chat,
    history,
    busy: () => switching,
    organized: () => workspaces.loaded && !history.workspace.pending,
    connectPage: () => {
      if (page && page !== "chat") open("chat")
    },
    openSession,
    cancelStartup: () => {
      latestPetTap++
      startup.cancel()
      alerts?.cancel()
    },
  })
}
if (ohos)
  window.addEventListener("dsh:ohos-unavailable", () => {
    // Keep unsaved drafts accessible until the user chooses to leave the page.
    recovery.reset(false)
    navigation.setHost(host, false, true)
    const dialog = modal(tr("已断线"))
    dialog.append(el("p", "", errorText(new Error("ohos/bridge-unavailable"))))
    dialog.showModal()
  })
if (!mobile && !ohos) {
  Events.On("desktop:pair", () => open("devices"))
  Events.On(Events.Types.Common.WindowHide, () => chat.leaveForeground())
  Events.On(Events.Types.Common.WindowMinimise, () => chat.leaveForeground())
}
chat.exportButton.onclick = () => chat.export(history.current?.title || tr("DSH Go 对话"))
main.append(chat.root)
mountNavigation()
if (!ohos) void startWorkshop(open)
history.reset(false)
if (mobile) {
  window.addEventListener("dsh:open-companion", openCompanion)
  openCompanion()
}
if (!page) open("chat")
if (mobile)
  showReplay = watchReplayOpen(
    () => switching,
    () => (canChat ? { host, generation } : undefined),
    async (text, current, photos, documents) => {
      const problem = await chat.appendSharedText(text, current, photos, documents)
      if (!problem && current()) openSession("")
      return problem
    },
    startup.cancel,
  )
