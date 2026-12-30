import { tr } from "./i18n"
import { updatePet } from "./petMood"
import { openSpeechInput } from "./tools/speechInput"
import { VoiceCall } from "./tools/voiceCall"
import { ArrowDown, FileDown, Phone, RefreshCw } from "lucide"
import { api, type ChatEvent, type Image, type Message } from "./api"
import { confirmCommand, executeCommand } from "./chatCommands"
import { roomProblem } from "./roomProblem"
import type { SlashChoice } from "./slash"
import { Composer, Draft } from "./composer"
import { withQuote } from "./quote"
import { KeepSharedDocuments } from "../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { releasePendingFiles, sendFiles, type DraftFile } from "./promptFiles"
import { mergeSharedText } from "./shareText"
import { DraftStore } from "./draftStore"
import { showDraftImport } from "./draftImport"
import { ChatStarters } from "./chatStarters"
import type { NewChatFolder } from "./newChatFolder"
import { RemoteWorkspace } from "./recentWorkspace"
import { workspaceLabel } from "./workspaceOrganization"
import { NewChatOptions } from "./newChatOptions"
import type { ReplyTarget } from "./replyVersions"
import type { ReplyIndex } from "./replyIndex"
import { reviewExport } from "./export"
import { Compaction } from "./compaction"
import { Timeline } from "./timeline"
import { TodoDock } from "./todos"
import { GoalDock } from "./goalDock"
import { ChatHistory } from "./chatHistory"
import { ChatActivity } from "./chatActivity"
import { ChatQuickActions } from "./chatQuickActions"
import { ChatUI } from "./chatUI"
import { streamMarkdown } from "./streamMarkdown"
import { Usage } from "./usage"
import { SessionPanels } from "./sessionPanels"
import { Inbox } from "./inbox"
import { maskSecrets } from "./privacy"
import type { QuestionDraft } from "./question"
import { pendingQuestions, requestCard, updateApproval, relabelRequest } from "./requests"
import { button, el, errorText, iconButton, notify, setIconTitle } from "./ui"

export class Chat {
  readonly root = el("section", "chat")
  private scroll = el("div", "chat-scroll")
  readonly exportButton = iconButton(tr("导出对话"), FileDown)
  private history = new ChatHistory(
    this.scroll,
    this.exportButton,
    (id, draft, send) => {
      if (draft) {
        releasePendingFiles(this.drafts.get(id)?.files ?? [])
        this.drafts.set(id, draft)
        this.store?.change(id, draft.text)
      }
      this.refresh()
      this.open(id)
      if (send) this.composer.submitDraft()
    },
    text => (this.status.textContent = text),
    target => this.openReply(target),
    passage => {
      if (!this.composer.quote(passage)) notify(tr("草稿正在发送，请稍后重试。"))
    },
    (id, scope, text, key) => this.replyToCard(id, scope, text, key),
  )
  readonly artifactsButton = this.history.artifacts.button
  readonly panels = new SessionPanels()
  private timeline = new Timeline()
  private todos = new TodoDock()
  private goal = new GoalDock()
  private usage = new Usage()
  private inbox = new Inbox(
    text => this.composer.restoreText(text),
    idle => this.history.setIdle(idle),
  )
  private draft = el("div", "streaming")
  private pending = el("div", "requests")
  private status = el("div", "chat-status")
  private runningStatus = new ChatActivity(this.status)
  private quickActions = new ChatQuickActions(text => {
    if (this.root.hidden || this.call) return false
    return this.composer.insertQuickAction(text)
  })
  private chatUI = new ChatUI(
    hidden => {
      this.history.setHidden(hidden)
      this.runningStatus.setHidden(!!hidden.activityStrip, !!hidden.whaleTail, hidden.tokenCount)
      this.todos.setHidden(!!hidden.todoPill)
      this.goal.setHidden(!!hidden.goalBar)
      this.panels.setHidden(!!hidden.pluginCapsule)
      this.bottom()
    },
    this.quickActions,
  )
  private jump = iconButton(tr("回到底部"), ArrowDown)
  private requests = new Map<string, HTMLElement>()
  private questionDrafts = new Map<string, QuestionDraft>()
  private updateQuestions = () => this.composer.setQuestions(pendingQuestions(this.requests))
  private drafts = new Map<string, Draft>()
  private draftScope = Symbol()
  private welcome = el("div", "new-chat")
  private choices = el("div", "new-chat-choices")
  private starters = new ChatStarters(this.welcome, (text, custom) => {
    if (this.root.hidden || this.call) return
    return custom ? this.composer.insertQuickAction(text) : this.composer.restoreText(text)
  })
  private options = new NewChatOptions(draft => {
    this.store?.change(this.active, draft.text, draft.setup)
    void this.flushDrafts()
  })
  private store?: DraftStore
  private composer: Composer
  private cloud = false
  private subagent = false
  private compaction = new Compaction()
  private active = ""
  private callButton = iconButton(tr("语音通话"), Phone)
  private call?: VoiceCall
  private scope = ""
  private running = false
  private working = false
  private workspaceID = ""
  private recent?: RemoteWorkspace
  private workspaceLabel = ""
  private workspacePending = false
  private connection?: Promise<string>
  private watching = Promise.resolve()
  private followBottom = true
  private snapshot = Promise.resolve("")
  private firstSnapshot?: (scope: string) => void

  constructor(
    private selected: (id: string) => void,
    private refresh: () => void,
    private waiting: (count: number) => void,
    private appCommand?: (name: string) => void,
    private folder?: NewChatFolder,
  ) {
    this.exportButton.hidden = true
    if (folder) this.choices.append(folder.root)
    this.welcome.append(el("div", "brand-mark"), el("h2", "", tr("想从哪里开始？")), this.choices)
    this.scroll.append(this.welcome, this.history.root, this.draft)
    this.pending.setAttribute("aria-live", "polite")
    this.status.setAttribute("role", "status")
    this.callButton.classList.add("start-call")
    this.callButton.onclick = () => this.beginCall()
    this.composer = new Composer(
      input => this.send(input),
      () => api.cancel(this.active, this.scope),
      {
        session: true,
        usage: this.usage.root,
        command: (draft, choice, line) => this.command(draft, choice, line),
        call:
          typeof AudioContext !== "undefined" &&
          (api.callPlatform ||
            (import.meta.env.MODE !== "ohos" &&
              typeof OfflineAudioContext !== "undefined" &&
              typeof navigator.mediaDevices?.getUserMedia === "function"))
            ? this.callButton
            : undefined,
        speech: insert => {
          this.stopReading()
          return openSpeechInput(insert)
        },
        edited: text => this.store?.change(this.active, text, this.drafts.get(this.active)?.setup),
      },
    )
    const dock = el("div", "dock")
    dock.append(
      this.jump,
      this.status,
      this.pending,
      this.timeline.root,
      this.todos.root,
      this.goal.root,
      this.inbox.root,
      this.compaction.root,
      this.history.reading.root,
      this.quickActions.root,
      this.composer.root,
    )
    this.root.append(this.scroll, dock)

    this.scroll.onscroll = () => {
      const { scrollTop, scrollHeight, clientHeight } = this.scroll
      this.followBottom = scrollHeight - scrollTop - clientHeight < 52
      this.jump.hidden = this.followBottom
    }
    this.jump.onclick = () => this.bottom(true)
    this.jump.hidden = true
    new ResizeObserver(() => this.bottom()).observe(this.scroll)
    api.onChat(event => this.apply(event))
    this.show("")
  }

  get hasDrafts() {
    return [...this.drafts.values()].some(
      d => d.text || d.quote || d.setup || d.images.length || d.files.length || d.loading,
    )
  }

  get draftsReady() {
    return this.store?.ready
  }

  get calling() {
    return !!this.call
  }

  openVoiceInput() {
    if (!this.root.hidden && !this.active && !this.call) this.composer.openVoiceInput()
  }

  get sessionID() {
    return this.active
  }

  setReplyIndex(index: ReplyIndex, available: ReadonlySet<string>) {
    this.history.setReplyIndex(index, available)
  }

  private async openReply(target: ReplyTarget) {
    this.open(target.sessionId)
    const scope = await this.snapshot
    if (!scope || this.scope !== scope || this.active !== target.sessionId || this.root.hidden) return
    this.followBottom = false
    await this.history.reveal(target)
  }

  setCloud(connected: boolean) {
    this.cloud = connected
    this.composer.slash?.setExportAvailable(!connected)
  }

  stopReading() {
    this.history.reading.stop()
  }

  stopCall() {
    this.call?.stop()
  }

  leaveForeground() {
    this.composer.retirePicker()
    this.stopCall()
    this.hideDocument()
  }

  // A call handles document visibility itself. Navigation always hangs up.
  hideDocument() {
    this.retireSubmission()
    this.runningStatus.suspend(true)
    this.panels.close()
    this.settleSnapshot("")
    this.compaction.pause()
    this.composer.leaveEditor()
    this.stopReading()
    this.history.stopTranslations()
  }

  private beginCall() {
    if (this.call || this.root.hidden || this.callButton.hidden) return
    if (this.drafts.get(this.active)?.setup) return notify(tr("请先发送草稿或清除待应用的设置，再开始语音通话。"))
    if (this.running || this.requests.size || this.drafts.get(this.active)?.sending)
      return notify(tr("请先完成当前回合并处理待办请求。"))
    if (this.active && !this.scope) return notify(tr("正在同步对话…"))
    this.stopReading()
    this.composer.closeSuggestions()
    const folder = this.folder?.target
    this.call = new VoiceCall(
      this.active,
      this.scope,
      id => {
        if (folder !== this.folder?.target)
          return this.call?.stop(tr("通话已结束。对话状态发生变化，请核对消息后再试。"))
        if (folder) folder.owner.change({ kind: "assign", id: folder.id }, [id])
        this.show(id, true)
        this.refresh()
        void this.watch(id)
      },
      () => {
        this.call = undefined
        this.root.classList.remove("calling")
      },
    )
    this.root.classList.add("calling")
    this.composer.root.before(this.call.root)
    this.call.confirm(
      !this.active && this.workspaceID ? { id: this.workspaceID, label: this.workspaceLabel } : undefined,
    )
  }

  enterForeground() {
    this.runningStatus.suspend(!!this.root.hidden)
    if (!document.hidden && !this.root.hidden) this.compaction.resume()
  }

  focus() {
    this.enterForeground()
    this.composer.focus()
    this.bottom()
  }

  relabel() {
    this.stopCall()
    setIconTitle(this.callButton, tr("语音通话"))
    setIconTitle(this.exportButton, tr("导出对话"))
    setIconTitle(this.jump, tr("回到底部"))
    this.root.querySelector(".new-chat h2")!.textContent = tr("想从哪里开始？")
    this.showSuggestions()
    this.composer.relabel()
    this.options.relabel()
    for (const card of this.requests.values()) relabelRequest(card)
    this.waiting(this.requests.size)
    this.history.relabel()
    this.usage.relabel()
    this.panels.relabel()
    this.timeline.relabel()
    this.todos.relabel()
    this.goal.relabel()
    this.inbox.relabel()
    this.runningStatus.relabel()
    this.quickActions.relabel()
  }

  async useSkill(name: string) {
    const store = this.store
    const id = this.active
    const draft = this.drafts.get(id)
    const workspace = this.workspaceID
    await store?.ready
    if (
      store !== this.store ||
      id !== this.active ||
      draft !== this.drafts.get(id) ||
      this.root.hidden ||
      (!id && workspace !== this.workspaceID)
    )
      return
    notify(this.composer.insertSkill(name) ? tr("已放进输入框") : tr("草稿正在发送，请稍后重试。"))
  }

  importDraft(scope: string) {
    const store = this.store
    const id = this.active
    const chat = this.scope
    const workspace = this.workspaceID
    const draft = this.drafts.get(id)
    return showDraftImport(scope, id, async (text, dialog) => {
      await store?.ready
      if (
        !dialog.open ||
        this.root.hidden ||
        store !== this.store ||
        id !== this.active ||
        chat !== this.scope ||
        (!id && workspace !== this.workspaceID) ||
        !draft ||
        draft !== this.drafts.get(id)
      )
        return tr("预览已失效，请重新选择偏好文件。")
      if (
        draft.text ||
        draft.files.length ||
        draft.images.length ||
        draft.quote ||
        !this.composer.restoreText(text)
      )
        return tr("请先处理当前输入框中的草稿。")
      return ""
    })
  }

  async appendSharedText(text: string, current: () => boolean, photos?: Image[], documents?: DraftFile[]) {
    const store = this.store
    await store?.ready
    if (!current() || !store || store !== this.store || this.call) return tr("无法添加分享的文字，请重新分享。")
    if (!store.loaded) return tr("无法访问安全存储，草稿可能无法在重启后恢复。")
    const existing = this.drafts.get("")
    const draft = existing ?? new Draft()
    const held = documents?.flatMap(file => "handle" in file ? [file.handle] : []) ?? []
    const release = () => releasePendingFiles((documents ?? []).map(file => ({ file })))
    if (held.length) {
      // Check draft capacity first so the user can change the selection
      // without giving up this preview. Recheck after crossing the bridge.
      const check = { ...draft, images: draft.images.slice(), files: draft.files.slice() }
      const issue = mergeSharedText(check, text, photos, documents)
      if (issue) return issue
      try {
        await KeepSharedDocuments(held)
      } catch {
        release()
        return tr("无法读取所选文件，请检查文件是否仍可访问。")
      }
      if (!current() || store !== this.store || this.drafts.get("") !== existing || this.call) {
        release()
        return tr("无法读取所选文件，请检查文件是否仍可访问。")
      }
    }
    const previous = draft.text
    const problem = mergeSharedText(draft, text, photos, documents)
    if (problem) {
      release()
      return problem
    }
    this.drafts.set("", draft)
    if (draft.text !== previous) store.change("", draft.text, draft.setup)
    // Filling directly avoids interpreting external text as a slash command
    // or a path completion request.
    if (!this.active) this.composer.fill(draft, true)
    return ""
  }

  async usePrompt(text: string) {
    const store = this.store
    await store?.ready
    if (store !== this.store || this.active) return
    if (!this.composer.restoreText(text)) this.status.textContent = tr("草稿正在发送，请稍后重试。")
  }

  flushDrafts() {
    return this.store?.flush()
  }

  resumeDrafts() {
    return this.store?.resume()
  }

  bindDrafts(connected: boolean, clearSelection = false) {
    this.store?.close()
    this.store = connected
      ? new DraftStore((id, text, setup) => {
          const draft = this.drafts.get(id) ?? new Draft()
          if (draft.sending || draft.text || draft.setup) return
          draft.text = text
          draft.setup = setup
          this.drafts.set(id, draft)
          if (this.active === id) {
            this.composer.fill(draft, !id)
            this.options.bind(draft, !!id)
          }
        })
      : undefined
    this.showSuggestions()
    if (clearSelection) this.store?.select("")
    return this.store?.startupSession
  }

  private showSuggestions() {
    this.starters.bind(this.active, this.store?.ready)
  }

  reset() {
    this.composer.slash?.reset()
    this.history.clearReplyIndex()
    this.bindDrafts(false)
    for (const draft of this.drafts.values()) releasePendingFiles(draft.files)
    this.drafts.clear()
    this.questionDrafts.clear()
    this.show("")
  }

  resume() {
    this.stopCall()
    this.selected(this.active)
    if (this.active) this.synchronizing()
    void this.watch(this.active)
  }

  remove(id: string) {
    this.store?.change(id, "")
    releasePendingFiles(this.drafts.get(id)?.files ?? [])
    this.drafts.delete(id)
    for (const [handle, draft] of this.questionDrafts) if (draft.sessionId === id) this.questionDrafts.delete(handle)
    if (id === this.active) this.open("")
  }

  open(id: string) {
    if (this.active !== id) {
      this.retireSubmission()
      this.show(id)
      void this.watch(id)
    } else if (!id) this.store?.select("")
    this.focus()
  }

  private show(id: string, creatingForCall = false) {
    this.settleSnapshot("")
    if (!creatingForCall) this.stopCall()
    this.scope = ""
    this.panels.bind("", "")
    this.compaction.bind("", "")
    this.subagent = false
    this.composer.bindSession(id, "")
    this.callButton.hidden = false
    this.active = id
    this.root.classList.toggle("is-new", !id)
    this.history.clear(id)
    this.goal.close()
    this.chatUI.close()
    this.usage.update()
    this.pending.inert = false
    this.timeline.reset()
    this.todos.update()
    this.inbox.reset()
    this.callButton.disabled = !id && this.workspacePending
    this.composer.syncing(!id && this.workspacePending)
    this.draft.replaceChildren()
    this.status.textContent = ""
    this.clearRequests()
    this.setRunning(false)
    if (!this.drafts.has(id)) this.drafts.set(id, new Draft())
    if (id) this.composer.root.before(this.options.root)
    else this.choices.append(this.options.root)
    this.showSuggestions()
    this.options.bind(this.drafts.get(id)!, !!id)
    this.composer.fill(this.drafts.get(id)!, !id)
    this.store?.select(id)
    this.selected(id)
    this.bottom(true)
  }

  bindConnection(connection?: Promise<string>) {
    this.connection = connection
    // A pending IPC call to the old Host must not block the new subscription.
    this.watching = Promise.resolve()
  }

  private watch(id: string) {
    // A new session may finish (or fail) its first follow while its options are
    // still being applied. Keep that result for the command waiting on it.
    this.settleSnapshot("")
    if (id) this.snapshot = new Promise(resolve => (this.firstSnapshot = resolve))
    this.status.textContent = id ? tr("正在同步对话…") : ""
    const owner = this.connection
    const current = () => owner === this.connection && id === this.active
    this.watching = this.watching
      .then(async () => {
        const connection = await owner
        if (!current()) return
        if (!connection) throw new Error(tr("主机已断开，请重新连接。"))
        if (id) await api.watch(id, this.history.cursor, connection)
        else await api.unwatch(connection)
      })
      .catch(e => {
        if (current()) this.showError(errorText(e))
      })
    return this.watching
  }

  remoteWorkspace(remote: boolean) {
    this.retireSubmission()
    this.recent?.registry(null)
    this.composer.setRecent(remote ? "" : undefined)
    this.recent = remote
      ? new RemoteWorkspace(space => this.composer.setRecent(space ? workspaceLabel(space, false) : ""))
      : undefined
    return this.recent
  }

  setWorkspace(id: string, label: string, pending = false) {
    if (!this.active && (id !== this.workspaceID || pending !== this.workspacePending)) this.retireSubmission()
    if (!this.active && id !== this.workspaceID)
      this.call?.stop(tr("通话已结束。对话状态发生变化，请核对消息后再试。"))
    this.workspaceID = id
    this.workspaceLabel = label
    this.workspacePending = pending
    this.composer.setWorkspace(label)
    if (!this.active) {
      this.callButton.disabled = pending
      this.composer.syncing(pending)
    }
  }

  private retireSubmission() {
    this.draftScope = Symbol()
    const draft = this.drafts.get("")
    if (!draft?.sending || draft.delivering) return
    // The old Composer.perform still owns its error and busy flag. Let the user
    // edit or resubmit immediately, even before the old create has settled.
    const next = Object.assign(new Draft(), draft, { sending: false, requestID: "" })
    this.drafts.set("", next)
    this.options.bind(next, false)
    this.composer.fill(next, true)
  }

  private submission(input: Draft) {
    const scope = this.draftScope
    return (id: string) =>
      scope === this.draftScope &&
      this.active === id &&
      this.drafts.get(id) === input &&
      !this.root.hidden &&
      !document.hidden
  }

  private async createFor(input: Draft, connection: string, current: (id: string) => boolean) {
    const folder = this.folder?.target
    let workspace = this.workspaceID
    const remote = !workspace && !input.cwd ? this.recent : undefined
    if (remote) {
      workspace = await remote.destination()
      if (!current("") || input.cwd || this.workspacePending || folder !== this.folder?.target)
        throw new Error(tr("已保留草稿，请返回对话后重新发送。"))
    }
    const result = await api.createNewChat(connection, input.cwd, workspace, input.setup?.preset || "")
    if (!current("")) throw new Error(tr("已保留草稿，请返回对话后重新发送。"))
    const id = result.sessionId
    if (folder !== this.folder?.target)
      throw new Error(tr("会话已创建，但文件夹选择已变更。草稿未发送，请检查会话列表。"))
    if (folder) folder.owner.change({ kind: "assign", id: folder.id }, [id])
    if (input.setup) {
      const { permission, provider, model, reasoningEffort } = input.setup
      input.setup = permission || model ? { permission, provider, model, reasoningEffort } : undefined
    }
    this.drafts.delete("")
    this.drafts.set(id, input)
    this.store?.change("", "")
    this.store?.change(id, input.text, input.setup)
    this.show(id)
    void this.watch(id)
    if (this.active === id && (result.workspaceFallback || result.usedPreset)) {
      const messages = []
      if (result.workspaceFallback) messages.push(tr("工作区已删除，新对话使用原工作目录。"))
      if (result.usedPreset) {
        const name = result.usedPresetName || result.usedPreset
        messages.push(
          result.missingPreset
            ? tr("预设「{0}」不可用，已使用「{1}」。", result.missingPreset, name)
            : tr("默认预设不可用，已使用「{0}」。", name),
        )
      }
      notify(messages.join(" "))
    }
    return id
  }

  private async prepare(input: Draft, connection: string, current: (id: string) => boolean) {
    const configured = !!input.setup
    const id = this.active || (await this.createFor(input, connection, current))
    if (!configured) return id
    const save = async () => {
      if (this.drafts.get(id) !== input) return
      this.store?.change(id, input.text, input.setup)
      if (this.active === id) this.options.bind(input, true)
      await this.flushDrafts()
    }
    // Move the draft to the new session before applying either setting. A
    // retry must resume at the first unconfirmed option, never recreate it.
    await this.flushDrafts()
    try {
      if (current(id) && input.setup?.permission) {
        const { permission, ...remaining } = input.setup
        await api.applyChatOption(connection, id, { permission })
        input.setup = remaining.model ? remaining : undefined
        await save()
      }
      if (current(id) && input.setup?.model) {
        await api.applyChatOption(connection, id, input.setup)
        input.setup = undefined
        await save()
      }
      return id
    } finally {
      this.refresh()
    }
  }

  private settleSnapshot(scope: string) {
    this.firstSnapshot?.(scope)
    this.firstSnapshot = undefined
  }

  private async command(input: Draft, choice: SlashChoice, line: string) {
    if (input.quote) return false
    this.stopCall()
    this.stopReading()
    let id = this.active
    const folder = this.folder?.target
    if (choice.kind === "app") {
      this.composer.lockQuote(input)
      this.appCommand!(choice.name)
    } else {
      const current = this.submission(input)
      let scope = this.scope
      line = await confirmCommand(choice.name, line)
      if (!line || scope !== this.scope || folder !== this.folder?.target || !current(id)) return false
      if (!id || input.setup) {
        const configured = !!input.setup
        const connection = await api.promptConnection()
        if (!current(id) || (!id && folder !== this.folder?.target)) return false
        id = await this.prepare(input, connection, current)
        if (!configured) this.refresh()
        if (!current(id)) return false
        // session/create returns before the initial session/follow snapshot.
        scope = this.scope || (await this.snapshot)
      }
      if (!scope || this.scope !== scope || !current(id) || input.quote) return false
      this.composer.lockQuote(input)
      const compact = this.cloud && line.trim() === "/compact" ? await this.compaction.start() : "unsupported"
      if (compact === "retain" || compact === "idle") return false
      if (compact === "unsupported") {
        if (this.scope !== scope || !current(id)) return false
        const result = await executeCommand(id, scope, line)
        if (this.scope === scope && id === this.active) {
          if (result.commandId) this.history.commands.acknowledge(this.history.root, choice.name, result)
          else if (result.kind === "success") notify(maskSecrets(result.text || tr("已完成")))
          else throw new Error(maskSecrets(result.text || tr("没有这个指令")))
          this.inbox.refresh()
          this.bottom()
        }
      }
      this.refresh()
    }
    this.clearStoredDraft(id, input)
    return true
  }

  private clearStoredDraft(id: string, input: Draft) {
    if (this.drafts.get(id) !== input) return
    this.store?.change(id, "", input.setup)
    void this.flushDrafts()
  }

  private async replyToCard(id: string, scope: string, text: string, key: string) {
    const current = () => this.active === id && this.scope === scope
    if (
      !current() ||
      this.subagent ||
      this.root.hidden ||
      this.running ||
      this.call ||
      this.draft.childElementCount ||
      this.requests.size ||
      this.drafts.get(id)?.sending
    ) {
      this.status.textContent = tr("当前暂时无法回复")
      return false
    }
    this.stopReading()
    try {
      // The scoped endpoint checks the active host/session and takes the inbox write lock.
      const mode = await api.sendDuringTurn(id, scope, "idle", text, key, [], [])
      if (mode !== "queue") throw new Error("unconfirmed")
      if (current()) this.bottom(true)
      return true
    } finally {
      if (current()) {
        this.inbox.refresh()
        this.refresh()
      }
    }
  }

  private async send(input: Draft) {
    this.stopCall()
    this.stopReading()
    const current = this.active
    const quote = input.quote
    const scope = this.scope
    const mode = this.composer.delivery!.mode
    if (mode === "answer") {
      const answer = this.composer.answer
      if (!answer || answer.disabled || this.root.hidden || document.hidden)
        throw new Error(tr("已保留草稿，请返回对话后重新发送。"))
      this.composer.lockQuote(input)
      await answer.submit(input.text.trim())
      this.clearStoredDraft(current, input)
      return
    }
    const turn =
      this.running && scope
        ? {
            mode,
            scope,
            current: () => this.active === current && this.scope === scope && this.drafts.get(current) === input,
          }
        : undefined
    const owns = this.submission(input)
    const folder = this.folder?.target
    const connection = input.files.length || input.setup || !current ? await api.promptConnection() : ""
    if (!owns(current) || (!current && folder !== this.folder?.target))
      throw new Error(tr("已保留草稿，请返回对话后重新发送。"))
    const id = await this.prepare(input, connection, owns)
    if (!owns(id) || quote !== input.quote || !input.requestID)
      throw new Error(tr("已保留草稿，请返回对话后重新发送。"))
    this.composer.lockQuote(input)
    try {
      const text = input.originalPrompt || withQuote(quote, input.text)
      if (connection || turn) {
        const actual = await sendFiles(connection, id, text, input.requestID, input.images, input.files, turn)
        if (turn?.current()) {
          this.composer.delivery!.reset()
          if (turn.mode === "interrupt" && actual === "steer") notify(tr("没能停下本轮，已作为插话发送"))
        }
      } else await api.send(id, text, input.requestID, input.images)
      this.clearStoredDraft(id, input)
      if (id === this.active) this.bottom(true)
    } finally {
      if (id === this.active) this.inbox.refresh()
      this.refresh()
    }
  }

  private clearRequests() {
    this.requests.clear()
    this.pending.replaceChildren()
    this.composer.setQuestions()
    this.waiting(0)
    updatePet("idle", false, "reset")
  }

  private synchronizing() {
    this.runningStatus.setRunning(false)
    this.composer.running(false)
    this.scope = ""
    this.panels.bind("", "")
    this.usage.update()
    this.compaction.bind("", "")
    this.composer.references?.bind("", "")
    this.composer.slash?.bind(this.active, "")
    this.timeline.reset()
    this.todos.update()
    this.inbox.reset()
    this.clearRequests()
    this.draft.replaceChildren()
    this.history.suspend()
    this.goal.close()
    this.chatUI.close()
    this.pending.inert = true
    this.composer.syncing(true)
    this.status.textContent = tr("正在同步对话…")
  }

  private showError(text: string) {
    this.settleSnapshot("")
    this.stopCall()
    this.synchronizing()
    this.status.textContent = text
    if (this.active) {
      const retry = button(tr("重新同步"), RefreshCw)
      retry.onclick = () => this.watch(this.active)
      this.status.append(retry)
    }
  }

  private apply(event: ChatEvent) {
    if (!this.active || event.sessionId !== this.active) return
    this.call?.event(event)
    switch (event.type) {
      case "reset":
        this.synchronizing()
        break
      case "snapshot":
        // The mux replays its still-pending requests before the snapshot.
        for (const [id, draft] of this.questionDrafts) {
          if (draft.sessionId === this.active && !this.requests.has(id)) this.questionDrafts.delete(id)
        }
        if (this.scope !== event.scope) {
          this.usage.update()
          this.runningStatus.setRunning(false)
        }
        this.scope = event.scope ?? ""
        this.panels.bind(this.active, this.cloud ? "" : this.scope)
        this.settleSnapshot(this.scope)
        if (this.cloud && !event.subagent) {
          this.compaction.bind(this.active, this.scope)
          this.enterForeground()
        }
        this.subagent = !!event.subagent
        this.composer.bindSession(this.active, this.scope, this.subagent)
        this.callButton.hidden = this.subagent
        this.pending.inert = false
        this.composer.syncing(false)
        this.history.snapshot(event)
        this.chatUI.bind(this.active, this.scope)
        this.goal.bind(this.active, this.scope)
        this.todos.update(event.todos, !!event.running)
        this.inbox.open(this.active, !!event.running)
        this.draft.replaceChildren()
        this.setRunning(!!event.running, event.toolActive)
        this.runningStatus.idle(!!event.toolActive)
        this.runningStatus.compact(!!event.compacting)
        this.bottom()
        break
      case "todos":
        if (this.scope && this.scope === event.scope) {
          this.todos.update(event.todos, this.running)
          this.bottom()
        }
        break
      case "usage":
        if (this.scope && this.scope === event.scope) this.usage.update(event.usage)
        break
      case "timeline":
        if (this.scope && this.scope === event.scope)
          this.timeline.update(this.active, this.scope, event.timeline, !!event.timelineEditable)
        break
      case "continuation":
        this.history.continuation.offer(event.scope ?? "", event.continuation)
        break
      case "commands":
        this.composer.slash?.refresh()
        break
      case "inbox":
        this.inbox.refresh()
        break
      case "pulse":
        if (event.scope && event.scope !== this.scope) break
        if (event.pulse) this.runningStatus.observe(event.pulse)
        else this.runningStatus.compact(!!event.compacting)
        break
      case "activity":
        if (event.pulse) this.runningStatus.observe(event.pulse)
        else this.runningStatus.idle(!!event.toolActive)
        if (!event.toolActive) this.history.toolsIdle()
        this.activity(!!event.toolActive)
        break
      case "append":
        if (event.message?.role !== "command") {
          this.runningStatus.idle(!!event.toolActive)
          this.activity(!!event.toolActive)
          this.draft.replaceChildren()
        }
        if (event.message) this.history.append(event.message)
        if (!event.toolActive) this.history.toolsIdle()
        this.bottom()
        break
      case "draft":
        if (event.message) {
          if (event.pulse) this.runningStatus.observe(event.pulse)
          else if (event.message.text || event.message.reasoning)
            this.runningStatus.observe({ kind: event.message.text ? "writing" : "thinking" })
          else this.runningStatus.idle(false)
          this.activity(!!event.message.text.trimStart())
          this.stream(event.message)
        }
        this.bottom()
        break
      case "approval":
      case "question": {
        if (!event.eventId) return
        const existing = this.requests.get(event.eventId)
        if (existing) {
          if (event.type === "approval") updateApproval(existing, event)
          return
        }
        let draft = this.questionDrafts.get(event.eventId)
        if (event.type === "question" && draft?.sessionId !== this.active) {
          draft = { sessionId: this.active, answers: [] }
          this.questionDrafts.set(event.eventId, draft)
        }
        const card = requestCard(event, this.updateQuestions, draft)
        this.requests.set(event.eventId, card)
        this.updateQuestions()
        this.pending.append(card)
        this.waiting(this.requests.size)
        this.activity()
        break
      }
      case "resolved":
        if (event.eventId) {
          this.requests.get(event.eventId)?.remove()
          this.requests.delete(event.eventId)
          this.questionDrafts.delete(event.eventId)
          this.updateQuestions()
          this.waiting(this.requests.size)
          this.activity()
        }
        break
      case "status":
        if (event.scope && event.scope !== this.scope) return
        if (!event.running && event.scope === this.scope && event.artifacts?.length)
          this.history.artifacts.finish(this.history.root, event.artifacts)
        this.todos.update(event.todos, !!event.running)
        if (event.message?.forkSeq != null) this.history.finish(event.message)
        this.history.turnStatus(event)
        this.inbox.refresh(!!event.running)
        if (this.running && !event.running) this.refresh()
        this.setRunning(!!event.running, this.running && this.working, event.turnEnd)
        break
      case "error":
        this.runningStatus.setRunning(false)
        this.status.textContent = maskSecrets(event.text || tr("无法同步对话"))
        break
      case "disconnected":
        this.showError(roomProblem(event.text) ?? (event.text || tr("无法同步对话")))
        break
    }
  }

  export(title: string) {
    reviewExport(title, this.history.messages, this.history.hasMore)
  }

  private stream(message: Message) {
    if (!message.text && !message.reasoning) {
      this.history.discardStream()
      this.draft.replaceChildren()
      return
    }
    const details = this.history.streamThinking(message.reasoning ?? "")
    if (!this.draft.firstChild) {
      const row = el("article", "message assistant")
      const author = el("strong", "author", "DSH")
      author.prepend(el("i", "brand-mark"))
      row.append(author, details, el("div", "plain"))
      this.draft.append(row)
    }
    streamMarkdown(details.nextElementSibling!, message.text, message.role === "assistant" && !this.subagent)
  }

  private activity(working = this.working, end?: ChatEvent["turnEnd"]) {
    this.runningStatus.pending(
      this.requests.size ? (pendingQuestions(this.requests) ? "question" : "approval") : undefined,
    )
    this.working = working
    updatePet(!this.running ? "idle" : working ? "working" : "thinking", this.requests.size > 0, end)
  }

  private setRunning(value: boolean, working = false, end?: ChatEvent["turnEnd"]) {
    this.history.changes.setRunning(value)
    if (this.running && !value) this.bottom()
    this.timeline.setRunning(value)
    this.running = value
    this.activity(value && working, end)
    this.composer.running(value)
    this.runningStatus.setRunning(value)
  }

  private bottom(force = false) {
    if (force) this.followBottom = true
    if (this.followBottom) {
      this.scroll.scrollTop = this.scroll.scrollHeight
      this.jump.hidden = true
    }
  }
}
