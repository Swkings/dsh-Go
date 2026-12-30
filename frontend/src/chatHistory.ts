import { GitFork, History, Terminal } from "lucide"
import { api, type Message, type ChatEvent } from "./api"
import { tr } from "./i18n"
import { ThinkingBlock } from "./translation"
import { TurnFootnotes } from "./turnFootnotes"
import type { HiddenChatUI } from "./chatUI"
import { CommandLog } from "./commandLog"
import { TurnProcesses } from "./turnProcess"
import { ToolGroups } from "./toolGroups"
import { toolOutput } from "./toolOutput"
import { FileChanges } from "./fileChanges"
import { Artifacts } from "./artifacts"
import { Continuation } from "./continuation"
import { reportFork } from "./fork"
import { closeAttachment, renderAttachments } from "./attachment"
import { latestReply, promptAction, type OpenBranch } from "./promptActions"
import { quoteButton, userBubble } from "./quote"
import { ReplyVersions, replyAnchors, type ReplyTarget, type ReplySelection } from "./replyVersions"
import type { ReplyIndex } from "./replyIndex"
import { maskSecrets, withoutAppNotes } from "./privacy"
import { ReadAloud } from "./tools/speechRead"
import { fenceBareReply } from "./dshUIReply"
import { button, copyButton, el, errorText, icon, iconButton } from "./ui"
import { assistantMarkdown, disposeCards } from "./dshUI"
import { pluginView } from "./dshUIPlugin"
import { markReply, replyMessage, ReplyHistory, type SendReply } from "./dshUIReplyHistory"

function renderMessage(
  message: Message,
  id: string,
  scope: string,
  reading: ReadAloud,
  thinking?: HTMLElement,
  quote?: (text: string) => void,
  previous?: HTMLElement,
) {
  const row = el("article", "message " + message.role)
  row.dataset.seq = String(message.seq)
  if (message.role === "tool") {
    const card =
      !message.toolStart && !message.toolFailed && message.toolView && pluginView(message.toolView, "toolCard")
    if (card) row.append(card)
    if ((message.fileChange || message.toolView) && !message.text && !message.attachments?.length) {
      row.hidden = !card
      return row
    }
    const log = el("details")
    const label = el("summary", "", tr("工具输出"))
    label.prepend(icon(Terminal, 15))
    log.append(label, toolOutput(message.text))
    renderAttachments(log, id, scope, message)
    row.append(log)
    return row
  }
  const text = maskSecrets(message.role === "user" ? withoutAppNotes(message.text) : message.text)
  if (message.role === "assistant") {
    const author = el("strong", "author", "DSH")
    author.prepend(el("i", "brand-mark"))
    row.append(author)
  }
  if (thinking) row.append(thinking)
  const actions = el("div", "message-actions")
  if (text) actions.append(copyButton(() => text))
  if (text && message.role === "user") {
    const { bubble, source, body } = userBubble(text)
    markReply(row, source, text)
    row.append(bubble)
    if (quote && body.trim()) actions.append(quoteButton(source, body, quote))
  } else if (text && message.role === "assistant") {
    const content = assistantMarkdown(text, previous)
    replyMessage(row, content, text, previous)
    row.append(content)
    if (quote && text.trim()) actions.append(quoteButton(content, text, quote))
  } else if (text) row.append(el("div", "plain", text))
  renderAttachments(row, id, scope, message)
  if (text && message.role === "assistant" && (typeof AudioContext !== "undefined" || api.hasSystemVoice))
    actions.append(reading.button(api.hasSystemVoice ? fenceBareReply(text) : text))
  row.append(actions)
  return row
}

export class ChatHistory {
  readonly reading = new ReadAloud()
  readonly continuation = new Continuation()
  readonly root = el("div", "history")
  private processes = new TurnProcesses(this.root)
  private footnotes = new TurnFootnotes(this.root)
  private tools = new ToolGroups()
  readonly commands = new CommandLog()
  readonly changes = new FileChanges()
  readonly artifacts = new Artifacts()
  private records: Message[] = []

  get messages() {
    return this.records.filter(row => row.role !== "command")
  }

  cursor = -1
  hasMore = false
  private before = 0
  private active = ""
  private scope = ""
  private blocks: ThinkingBlock[] = []
  private hideReasoning = false
  private live?: ThinkingBlock
  private subagent = false
  private idle = false
  private cardReplies = new ReplyHistory(this.root, () => this.syncReplies())
  private versions?: ReplyVersions
  private index?: ReplyIndex
  private available?: ReadonlySet<string>
  constructor(
    private scroll: HTMLElement,
    private exportButton: HTMLButtonElement,
    private forked: OpenBranch,
    private status: (text: string) => void,
    openReply?: (target: ReplyTarget) => void,
    private quote?: (text: string) => void,
    private sendReply?: SendReply,
  ) {
    this.root.setAttribute("role", "log")
    this.root.addEventListener("turn-preference", () => this.processes.rebuild(this.records))
    if (openReply) this.versions = new ReplyVersions(this.root, openReply)
  }

  setReplyIndex(index: ReplyIndex, available: ReadonlySet<string>) {
    this.index = index
    this.available = available
    this.updateVersions()
  }

  private updateVersions() {
    if (!this.versions || !this.index || !this.scope || this.subagent) return this.versions?.reset()
    const selections = new Map<number, ReplySelection>()
    for (const row of this.records) {
      if (row.role !== "user") continue
      const result = this.index.selectionFor(this.active, row.seq, this.available)
      if (result) selections.set(row.seq, result)
    }
    this.versions.update(this.records, selections)
  }

  streamThinking(text: string) {
    if (!this.live) this.tools.end()
    this.live ??= new ThinkingBlock(this.active, this.scope, this.hideReasoning)
    return this.live.update(text, true)
  }

  discardStream() {
    this.live?.dispose()
    this.live = undefined
  }

  stopTranslations() {
    this.live?.pause()
    for (const block of this.blocks) block.pause()
  }

  private discardHistory() {
    this.root.querySelector<HTMLDialogElement>(":scope > .tool-output-page[open]")?.close()
    for (const block of this.blocks) block.dispose()
    this.blocks = []
  }

  suspend() {
    this.footnotes.close()
    disposeCards(this.root)
    this.versions?.reset()
    this.discardStream()
    this.discardHistory()
    this.reading.stop()
    this.continuation.reset()
    this.changes.reset()
    this.artifacts.suspend()
    closeAttachment()
    this.root.inert = true
    this.idle = false
    this.scope = ""
    this.syncReplies()
  }

  clear(id: string) {
    this.suspend()
    this.active = id
    this.root.replaceChildren()
    this.root.inert = false
    this.exportButton.hidden = true
    this.commands.clear()
    this.records = []
    this.processes.reset()
    this.footnotes.marks = []
    this.tools.reset()
    this.artifacts.groups = []
    this.cursor = -1
    this.hasMore = false
  }

  clearReplyIndex() {
    this.index = undefined
    this.available = undefined
    this.versions?.reset()
  }

  relabel() {
    this.live?.relabel()
    this.paint()
  }

  setHidden(hidden: HiddenChatUI) {
    const reasoningChanged = this.hideReasoning !== !!hidden.reasoningDetails
    this.hideReasoning = !!hidden.reasoningDetails
    const previous = this.footnotes.hidden
    this.footnotes.hidden = hidden
    if (this.root.inert) return
    const footerChanged = previous.turnFooter !== hidden.turnFooter || previous.tokenCount !== hidden.tokenCount
    if (!reasoningChanged && !footerChanged) return
    const top = this.scroll.getBoundingClientRect().top
    const rows = this.root.querySelectorAll<HTMLElement>(
      ":scope > .message:not([hidden],.turn-hidden,.tool-hidden)",
    )
    const anchor = Array.from(rows).find(row => row.getBoundingClientRect().bottom > top)
    const before = anchor?.getBoundingClientRect().top
    if (reasoningChanged) {
      this.live?.setHidden(this.hideReasoning)
      for (const block of this.blocks) block.setHidden(this.hideReasoning)
      this.processes.rebuild(this.records)
    }
    if (footerChanged) this.footnotes.paint(this.processes.edges)
    if (anchor && before !== undefined) this.scroll.scrollTop += anchor.getBoundingClientRect().top - before
  }

  snapshot(event: ChatEvent) {
    this.discardStream()
    this.commands.clear()
    const sameScope = !this.root.inert && this.scope === (event.scope ?? "")
    this.scope = event.scope ?? ""
    this.subagent = !!event.subagent
    this.idle = false
    const first = event.beforeSeq ?? 0
    const rows = event.messages ?? []
    // The Go follow fills the gap up to the new snapshot. Keep only the
    // already loaded prefix, replacing the overlapping suffix with host data.
    if (this.cursor >= 0 && event.hasMore && first > this.before && (event.cursor ?? -1) >= this.cursor) {
      this.records = this.records.filter(row => row.seq < first).concat(rows)
      this.artifacts.groups = this.artifacts.groups.filter(group => group.endSeq < first)
      this.processes.edges = this.processes.edges.filter(edge => edge.seq < first)
      this.footnotes.marks = this.footnotes.marks.filter(point => point.seq < first)
    } else {
      this.records = rows.slice()
      this.processes.edges = []
      this.footnotes.marks = []
      this.artifacts.groups = []
      this.before = first
      this.hasMore = !!event.hasMore
    }
    this.artifacts.groups.push(...(event.artifacts ?? []))
    this.processes.edges.push(...(event.turns ?? []))
    this.footnotes.marks.push(...(event.marks ?? []))
    this.cursor = event.cursor ?? -1
    this.root.inert = false
    this.paint(!!event.running, sameScope, !!event.toolActive)
  }

  private paint(running?: boolean, keepAnswers = true, toolActive?: boolean) {
    this.footnotes.close()
    this.discardHistory()
    this.reading.stop()
    closeAttachment()
    const viewport = this.scroll.getBoundingClientRect()
    const expanded = new Set<string>()
    const previous = new Map<number, HTMLElement>()
    let anchor: HTMLElement | undefined
    for (const row of this.root.querySelectorAll<HTMLElement>(".message")) {
      if (keepAnswers) previous.set(Number(row.dataset.seq), row)
      // Opening a card's source must never open the reasoning block on repaint.
      row.querySelectorAll("details").forEach((detail, index) => {
        if (detail.open) expanded.add(row.dataset.seq + ":" + index)
      })
      if (
        !anchor &&
        !row.matches(".turn-hidden, .tool-hidden, [hidden]") &&
        row.getBoundingClientRect().bottom > viewport.top
      )
        anchor = row
    }
    const top = anchor?.getBoundingClientRect().top
    this.root.replaceChildren(
      ...this.records.flatMap(msg => {
        if (msg.role === "command") return this.commands.record(msg) ?? []
        const row = this.render(msg, undefined, previous.get(msg.seq))
        row.querySelectorAll("details").forEach((detail, index) => {
          if (!detail.hidden && expanded.has(row.dataset.seq + ":" + index)) detail.open = true
        })
        return row
      }),
    )
    this.changes.rebuild(this.root, this.records, this.hasMore, running)
    this.paintArtifacts()
    this.tools.rebuild(this.root, this.records, this.processes.edges, running, toolActive)
    if (this.live) this.tools.end()
    this.processes.rebuild(this.records)
    this.footnotes.paint(this.processes.edges)
    this.updateVersions()
    this.setIdle(this.idle)
    if (this.hasMore) this.olderButton(this.before)
    this.exportButton.hidden = !this.messages.length
    if (anchor && top !== undefined) {
      const current = this.root.querySelector<HTMLElement>('[data-seq="' + anchor.dataset.seq + '"]')
      if (current) this.scroll.scrollTop += this.anchorTop(current) - top
    }
  }

  private paintArtifacts() {
    this.artifacts.rebuild(this.root, this.active, this.subagent ? "" : this.scope, this.hasMore)
  }

  toolsIdle() {
    this.tools.idle()
  }

  turnStatus(event: ChatEvent) {
    if (event.scope !== this.scope) return
    this.tools.status(event)
    if (!event.turns?.length) return
    this.processes.edges.push(...event.turns)
    this.footnotes.marks.push(...(event.marks ?? []))
    if (event.turns.some(edge => edge.completed)) this.processes.rebuild(this.records)
    if (event.turns.some(edge => !edge.start)) this.footnotes.paint(this.processes.edges)
  }

  append(message: Message) {
    this.records.push(message)
    this.cursor = message.seq
    if (message.role === "command") {
      this.tools.end()
      const row = this.commands.record(message)
      if (row) this.root.append(row)
      return
    }
    this.exportButton.hidden = false
    const live = this.live
    this.live = undefined
    const row = this.render(message, live)
    this.root.append(row)
    this.changes.append(message, row)
    this.tools.append(message, row)
    if (message.role === "user" || message.forkSeq != null) this.updateVersions()
    if (live && !this.root.contains(live.root)) live.dispose()
    this.setIdle(this.idle)
  }

  finish(message: Message) {
    const row = this.root.querySelector<HTMLElement>('[data-seq="' + message.seq + '"]')
    const index = this.records.findIndex(m => m.seq === message.seq)
    if (row && index >= 0) {
      this.records[index] = { ...this.records[index], forkSeq: message.forkSeq }
      this.addFork(row, message)
      this.updateVersions()
    }
  }

  private render(message: Message, live?: ThinkingBlock, previous?: HTMLElement) {
    let thinking: HTMLElement | undefined
    if (message.reasoning && message.role !== "tool") {
      const block = live?.matches(message.reasoning)
        ? live
        : new ThinkingBlock(this.active, this.scope, this.hideReasoning)
      this.blocks.push(block)
      thinking = block.update(message.reasoning)
    }
    const row = renderMessage(
      message,
      this.active,
      this.scope,
      this.reading,
      thinking,
      this.scope && !this.subagent ? this.quote : undefined,
      previous,
    )
    if (message.role === "user" && this.scope && !this.subagent)
      row
        .querySelector(".message-actions")!
        .append(promptAction(this.active, this.scope, message, false, this.forked, this.status))
    this.addFork(row, message)
    return row
  }

  private syncReplies() {
    this.cardReplies.sync(this.active, this.scope, this.idle, this.subagent ? undefined : this.sendReply)
  }

  setIdle(value: boolean) {
    let last = this.records.length - 1
    while (last >= 0 && this.records[last].role === "command") last--
    this.continuation.sync(this.root, this.active, this.scope, value, this.records[last], this.status)
    this.idle = value
    this.syncReplies()
    this.root.querySelector(".regenerate")?.remove()
    if (!value || !this.scope || this.subagent) return
    const latest = latestReply(this.records)
    if (!latest) return
    const actions = this.root.querySelector('[data-seq="' + latest.reply.seq + '"] .message-actions')
    actions?.append(promptAction(this.active, this.scope, latest.prompt, true, this.forked, this.status))
  }

  private addFork(row: HTMLElement, message: Message) {
    const cut = message.forkSeq
    if (message.role !== "assistant" || cut == null || row.querySelector(".fork")) return
    const branch = iconButton(tr("从此回合分叉"), GitFork)
    branch.classList.add("fork")
    branch.onclick = async () => {
      const source = this.active
      branch.disabled = true
      try {
        const result = await api.fork(source, cut)
        if (!this.root.contains(row)) return
        this.forked(result.sessionId)
        reportFork(result)
      } catch (e) {
        if (this.root.contains(row)) this.status(tr("分叉未确认 · {0}", errorText(e)))
      } finally {
        branch.disabled = false
      }
    }
    row.querySelector(".message-actions")!.append(branch)
  }

  async reveal({ promptSeq, afterReply }: ReplyTarget) {
    // Branch markers shift the new prompt. Load by the durable seq recorded
    // on this Host, even when the answer and the prompt span two pages.
    while (this.hasMore && this.before > promptSeq) {
      const more = this.root.querySelector<HTMLButtonElement>(".older")!
      if (more.disabled || !(await this.loadOlder(more, this.before))) return
    }
    const seq = afterReply ? (replyAnchors(this.records).get(promptSeq) ?? promptSeq) : promptSeq
    const row = this.root.querySelector<HTMLElement>('[data-seq="' + seq + '"]')
    if (row) {
      this.processes.reveal(row)
      this.tools.reveal(row)
    }
    row?.scrollIntoView({ block: "center" })
  }

  private anchorTop(row: HTMLElement) {
    return this.processes.anchor(this.tools.anchor(row)).getBoundingClientRect().top
  }

  private olderButton(beforeSeq: number) {
    const more = button(tr("加载更早消息"), History, "older")
    this.root.prepend(more)
    more.onclick = () => this.loadOlder(more, beforeSeq)
  }

  private async loadOlder(more: HTMLButtonElement, beforeSeq: number) {
    const id = this.active
    const scope = this.scope
    more.disabled = true
    try {
      const page = await api.history(id, beforeSeq)
      // A later snapshot replaces the whole history, even within one session.
      if (!this.root.contains(more) || scope !== this.scope) return false
      const anchor = this.root.querySelector<HTMLElement>(":scope > .message[data-seq]:not([hidden])")
      const top = anchor && this.anchorTop(anchor)
      const older = page.messages ?? []
      this.records.unshift(...older)
      this.artifacts.groups.unshift(...(page.artifacts ?? []))
      this.processes.edges.unshift(...(page.turns ?? []))
      this.footnotes.marks.unshift(...(page.marks ?? []))
      more.replaceWith(
        ...older.flatMap(message =>
          message.role === "command" ? (this.commands.record(message) ?? []) : this.render(message),
        ),
      )
      this.exportButton.hidden = !this.messages.length
      this.before = page.beforeSeq
      this.hasMore = page.hasMore
      this.changes.rebuild(this.root, this.records, this.hasMore)
      this.paintArtifacts()
      this.tools.rebuild(this.root, this.records, this.processes.edges)
      if (this.live) this.tools.end()
      this.processes.rebuild(this.records)
      this.footnotes.paint(this.processes.edges)
      this.updateVersions()
      this.setIdle(this.idle)
      if (this.hasMore) this.olderButton(page.beforeSeq)
      if (anchor && top !== null) this.scroll.scrollTop += this.anchorTop(anchor) - top
      return true
    } catch (error) {
      more.disabled = false
      more.textContent = tr("{0} · 重试", errorText(error))
      return false
    }
  }
}
