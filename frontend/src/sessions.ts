import { tr } from "./i18n"
import {
  ArchiveRestore,
  ChevronDown,
  Ellipsis,
  Folders,
  History,
  MessageSquare,
  MessageSquarePlus,
  Pin,
  RefreshCw,
  Search,
} from "lucide"
import { api, subscribe, type Session } from "./api"
import type { RemoteWorkspace } from "./recentWorkspace"
import { showSessionEditor } from "./sessionEditor"
import { WorkspacePicker } from "./workspacePicker"
import type { ReplyIndex } from "./replyIndex"
import { maskSecrets } from "./privacy"
import { pendingGroups, type SessionAttention } from "./sessionAttention"
import type { SessionArchive } from "./sessionArchive"
import { SessionDeletion } from "./sessionDeletion"
import { SessionUndo } from "./sessionUndo"
import { folderMark, showFolderEditor } from "./sessionFolderEditor"
import { showFolderImport } from "./sessionFolderImport"
import { showReplyImport } from "./replyImport"
import { NewChatFolder } from "./newChatFolder"
import { SessionFolderMoves } from "./sessionFolderMoves"
import { organizeRows, SessionFolders, type DrawerItem } from "./sessionFolders"
import { orderChoice } from "./sessionOrder"
import { SessionReads } from "./sessionReads"
import { highlight, SessionSearch } from "./sessionSearch"
import { button, el, errorText, icon, iconButton, setIconTitle } from "./ui"

type Filter = "pending" | "running" | "unread" | "archived"

type SessionUpdate =
  | { type: "ready" | "sessions"; scope?: string }
  | { type: "attention"; pending?: SessionAttention }
  | { type: "status"; sessionId: string; running: boolean }

function group(updatedAt: number) {
  const day = new Date()
  day.setHours(0, 0, 0, 0)
  if (updatedAt >= +day) return tr("今天")
  day.setDate(day.getDate() - 1)
  if (updatedAt >= +day) return tr("昨天")
  day.setDate(day.getDate() - 6)
  return updatedAt >= +day ? tr("近 7 天") : tr("更早")
}

export class SessionList {
  readonly root = el("section", "sessions")
  private attention: SessionAttention = {}
  private reads?: SessionReads
  private visible = false
  private filter?: Filter
  private filters = el("div", "session-filters")
  private controls = { pending: button(""), running: button(""), unread: button(""), archived: button("") }
  readonly workspace: WorkspacePicker
  private search = el("input")
  private matches = new SessionSearch(() => this.render())
  private results = new Map<string, HTMLButtonElement>()
  private composing = false
  private suspended = false
  private list = el("div", "session-list")
  private manage = iconButton(tr("管理文件夹"), Folders)
  private moves = new SessionFolderMoves()
  readonly newChatFolder = new NewChatFolder()
  folders?: SessionFolders
  private refreshButton = iconButton(tr("刷新会话"), RefreshCw)
  private rows: Session[] = []
  recent?: RemoteWorkspace
  private pinned: string[] = []
  private archived = new Set<string>()
  private archive?: SessionArchive
  private deletion?: SessionDeletion
  private deleted = new Set<string>()
  private revision = 0
  private undo = new SessionUndo(
    () => ({
      archive: this.archive,
      rows: this.rows,
      archived: this.archived,
      busy: this.suspended || this.refreshButton.disabled || !!this.problem || !!this.syncProblem,
      active: this.active,
      revision: this.revision,
    }),
    id => this.open(id),
    () => this.render(),
    () => void this.refresh(),
  )
  private replies?: ReplyIndex
  private version = 0
  private active = ""
  private editor?: HTMLDialogElement
  private connected = false
  private problem = ""
  private stop?: () => void
  private pendingRefresh?: number
  private syncProblem = ""

  constructor(
    private open: (id: string) => void,
    private removed: (id: string) => void,
    private changed: () => void,
    choose?: (id: string, label: string, pending: boolean) => void,
    private importDraft?: (scope: string) => HTMLDialogElement,
  ) {
    const header = el("div", "sessions-head")
    header.append(el("h2"), this.refreshButton, this.manage)
    this.manage.classList.add("session-folder-manage")
    this.manage.onclick = () => this.manageFolders()
    this.refreshButton.onclick = () => {
      this.folders?.refreshImport()
      this.updateSearch(true)
      if (this.stop) void this.refresh()
      else if (this.connected) this.watch()
    }
    this.search.type = "search"
    this.search.autocomplete = "off"
    this.search.spellcheck = false
    this.search.addEventListener("compositionstart", () => (this.composing = true))
    this.search.addEventListener("compositionend", () => {
      this.composing = false
      this.updateSearch()
    })
    this.search.oninput = event => {
      if (!(event instanceof InputEvent && event.isComposing)) this.updateSearch()
    }
    this.root.onkeydown = event => this.navigate(event)
    const input = el("label", "session-search")
    input.append(icon(Search, 15), this.search)
    for (const kind of Object.keys(this.controls) as Filter[]) {
      const control = this.controls[kind]
      control.className = "session-" + kind + "-filter"
      control.onclick = () => {
        this.filter = this.filter === kind ? undefined : kind
        this.render()
      }
      this.filters.append(control)
    }
    this.workspace = new WorkspacePicker(
      (id, label, pending) => choose?.(id, label, pending),
      () => this.render(),
    )
    this.workspace.root.addEventListener("change", () => (this.list.scrollTop = 0))
    this.root.append(header, this.workspace.container, input, this.filters, this.moves.notice, this.list)
    this.relabel()
  }
  relabel() {
    this.root.querySelector("h2")!.textContent = tr("最近对话")
    setIconTitle(this.refreshButton, tr("刷新会话"))
    setIconTitle(this.manage, tr("管理文件夹"))
    this.workspace.relabel()
    this.newChatFolder.bind(this.folders)
    this.search.placeholder = tr("在主机上搜索对话")
    this.search.title = tr("搜索标题、正文、目录或会话 ID")
    this.search.setAttribute("aria-label", this.search.title)
    this.render()
  }

  private navigate(event: KeyboardEvent) {
    if (this.composing || event.isComposing || event.keyCode === 229 || !this.search.value) return
    const inSearch = event.target === this.search
    if (event.key === "Escape") {
      event.preventDefault()
      event.stopPropagation()
      if (inSearch) {
        this.search.value = ""
        this.updateSearch()
      } else this.focus()
      return
    }
    if (event.altKey || event.metaKey || event.ctrlKey || event.shiftKey || !this.results.size) return
    if (inSearch && event.key === "Enter") {
      event.preventDefault()
      this.results.values().next().value?.click()
      return
    }
    if (event.key !== "ArrowDown" && event.key !== "ArrowUp") return
    const buttons = [...this.results.values()]
    const current = buttons.indexOf(event.target as HTMLButtonElement)
    if (!inSearch && current < 0) return
    event.preventDefault()
    const down = event.key === "ArrowDown"
    const next = inSearch ? (down ? 0 : buttons.length - 1) : current + (down ? 1 : -1)
    buttons[(next + buttons.length) % buttons.length].focus()
  }

  private updateSearch(retry = false) {
    if (this.composing || this.suspended || !this.connected) return
    this.matches.set(this.search.value, retry)
    if (!retry) this.list.scrollTop = 0
    this.render()
  }

  // Cancel pending input before Go swaps connections.
  suspendSearch() {
    this.suspended = true
    this.newChatFolder.choose("")
    this.undo.suspend()
    this.deletion?.close()
    this.moves.reset()
    this.folders?.order.observe([])
    this.matches.set("")
  }

  resumeSearch() {
    this.suspended = false
    if (this.search.value) this.updateSearch()
    else this.render()
  }

  focus() {
    this.search.focus()
    this.search.select()
  }

  setVisible(visible: boolean) {
    this.visible = visible
    if (!visible) this.folders?.order.observe([])
    if (visible) {
      this.observe()
      this.render()
    }
  }

  private observe() {
    this.reads?.observe(this.rows, this.visible ? this.active : "")
  }

  select(id: string) {
    this.revision++
    this.newChatFolder.choose("")
    this.active = id
    this.observe()
    this.render()
  }

  get current() {
    return this.rows.find(s => s.sessionId === this.active)
  }

  recentChats(limit: number) {
    return this.rows
      .filter(row => !row.internal && row.origin !== "side" && this.restorable(row))
      .slice(0, limit)
      .map(row => ({ id: row.sessionId, title: row.title.trim() || tr("未命名对话") }))
  }

  canRestore(id: string) {
    const row = this.rows.find(row => row.sessionId === id)
    return !!row && this.restorable(row)
  }

  private restorable(row: Session) {
    const id = row.sessionId
    return (
      !row.blank &&
      row.origin !== "subagent" &&
      !this.archived.has(id) &&
      !this.undo.hidden.has(id) &&
      (!this.workspace.members || this.workspace.members.has(id))
    )
  }

  get sessionIDs() {
    return new Set(this.rows.map(row => row.sessionId))
  }

  organize(pinned: string[], archived: string[]) {
    this.pinned = pinned
    this.archived = new Set(archived)
    this.render()
  }

  setReplyIndex(index: ReplyIndex) {
    this.replies = index
    this.render()
  }

  reset(connected: boolean, archive?: SessionArchive) {
    this.undo.reset()
    this.deletion?.close()
    this.deleted.clear()
    this.stop?.()
    this.stop = undefined
    this.syncProblem = ""
    window.clearTimeout(this.pendingRefresh)
    this.editor?.close()
    this.editor = undefined
    this.moves.reset()
    this.connected = connected
    this.version++
    this.attention = {}
    this.filter = undefined
    this.reads = undefined
    this.folders?.order.observe([])
    this.folders = undefined
    this.newChatFolder.bind()
    this.rows = []
    this.pinned = []
    this.archived.clear()
    this.workspace.reset(connected)
    this.archive = archive
    this.deletion =
      archive &&
      new SessionDeletion(
        archive,
        this.undo.hidden,
        id => {
          // Older session/list reads may still include an acknowledged deletion.
          this.deleted.add(id)
          this.rows = this.rows.filter(row => row.sessionId !== id)
          this.recent?.sessions(this.rows)
          this.folders?.removeSession(id)
          this.removed(id)
          this.changed()
          this.render()
        },
        () => void this.refresh(),
      )
    this.replies = undefined
    this.active = ""
    this.problem = ""
    this.composing = false
    this.search.value = ""
    this.matches.set("")
    this.search.parentElement!.hidden = !connected
    this.refreshButton.hidden = !connected
    if (connected) {
      const folders = new SessionFolders(() => {
        if (folders !== this.folders) return
        this.newChatFolder.bind(folders)
        this.render()
      })
      this.folders = folders
      void folders.load()
      const reads = (this.reads = new SessionReads())
      void reads.load().then(() => {
        if (this.reads !== reads) return
        this.observe()
        this.render()
      })
      this.watch()
    }
    this.render()
  }

  private watch() {
    this.refreshButton.disabled = true
    // A slow or unsupported mux must not block the HTTP list.
    this.scheduleRefresh()
    const stop = subscribe<SessionUpdate>(
      "sessions",
      {},
      event => {
        if (this.stop !== stop) return
        if (event.type === "attention") {
          this.attention = event.pending ?? {}
          this.render()
          return
        }
        if (event.type === "ready") {
          this.undo.reset(event.scope)
          this.deletion?.online(true)
          this.attention = {}
          this.render()
          this.syncProblem = ""
          void this.refresh()
          return
        }
        if (event.type === "status") {
          const row = this.rows.find(row => row.sessionId === event.sessionId)
          if (row) {
            row.running = event.running
            this.render()
            if (!this.refreshButton.disabled && (row.origin === "subagent" || (event.running && !row.blank)))
              return
          }
        }
        // An in-flight read may predate this event. Turn end can change title and ordering.
        this.version++
        this.scheduleRefresh()
      },
      error => {
        if (this.stop !== stop) return
        this.stop = undefined
        this.undo.reset()
        this.deletion?.online(false)
        this.attention = {}
        this.syncProblem = errorText(error) || tr("无法同步对话")
        this.render()
      },
    )
    this.stop = stop
  }

  private scheduleRefresh() {
    window.clearTimeout(this.pendingRefresh)
    this.pendingRefresh = window.setTimeout(() => this.refresh(), 400)
  }

  async refresh() {
    if (!this.connected) return
    window.clearTimeout(this.pendingRefresh)
    const version = ++this.version
    this.refreshButton.disabled = true
    try {
      const rows = await api.sessions()
      if (version !== this.version) return
      this.rows = rows
        .filter(row => !this.deleted.has(row.sessionId))
        .map(row => ({ ...row, title: maskSecrets(row.title), cwd: maskSecrets(row.cwd || "") }))
        .sort((a, b) => b.updatedAt - a.updatedAt)
      this.problem = ""
      this.recent?.sessions(this.rows)
      this.observe()
      this.changed()
    } catch (e) {
      if (version === this.version) {
        this.problem = errorText(e)
        this.recent?.sessions(null)
      }
    } finally {
      if (version === this.version) {
        this.refreshButton.disabled = false
        this.render()
      }
    }
  }

  private updateFilter(kind: Filter, title: string, count: number) {
    const control = this.controls[kind]
    control.hidden = !count && this.filter !== kind
    control.textContent = title + " · " + count
    control.setAttribute("aria-pressed", String(this.filter === kind))
  }

  private manageFolders(session?: Session) {
    const state = this.folders
    if (!state?.ready) return
    if (session) return this.trackEditor(this.moves.choose(state, [session]))
    const preferences = el("div", "folder-preferences")
    preferences.append(orderChoice(state.created, created => state.setCreated(created)))
    const bulk = button(
      this.archive?.pins.pinned || this.deletion ? tr("批量管理对话") : tr("批量移动对话"),
      undefined,
      "folder-bulk",
    )
    preferences.append(bulk)
    const dialog = showFolderEditor(state.folders, edit => state.change(edit), undefined, preferences)
    if (state.canImport) {
      const legacy = button(tr("导入旧版会话文件夹"), undefined, "folder-import")
      preferences.append(legacy)
      legacy.onclick = () => {
        if (!dialog.open || this.folders !== state || this.suspended) return
        dialog.close()
        this.trackEditor(showFolderImport(state))
      }
    }
    const scope = state.importScope
    const reads = this.reads
    if (scope && reads?.importScope === scope) {
      const unread = button(tr("恢复旧版未读标记"), undefined, "unread-import")
      preferences.append(unread)
      unread.onclick = () => {
        if (!dialog.open || this.reads !== reads || this.suspended) return
        dialog.close()
        this.trackEditor(reads.showImport(() => {
          if (this.reads === reads) this.render()
        }))
      }
    }
    const importDraft = this.importDraft
    if (scope && importDraft) {
      const draft = button(tr("恢复旧版文字草稿"), undefined, "draft-import")
      preferences.append(draft)
      draft.onclick = () => {
        if (!dialog.open || this.folders !== state || this.suspended) return
        dialog.close()
        this.trackEditor(importDraft(scope))
      }
    }
    if (scope && this.replies?.empty) {
      const replies = button(tr("导入旧版回答版本"), undefined, "reply-import")
      preferences.append(replies)
      replies.onclick = () => {
        if (!dialog.open || this.folders !== state || this.suspended) return
        dialog.close()
        this.trackEditor(showReplyImport(scope))
      }
    }
    bulk.onclick = () => {
      if (!dialog.open || this.folders !== state || this.suspended) return
      dialog.close()
      this.trackEditor(this.moves.select(state, this.archive?.pins, this.undo.action(), this.deletion))
    }
    this.trackEditor(dialog)
  }

  private trackEditor(dialog: HTMLDialogElement) {
    this.editor = dialog
    dialog.addEventListener("close", () => {
      if (this.editor === dialog) this.editor = undefined
    })
  }

  private render() {
    this.manage.hidden = !this.folders?.ready
    const terms = this.matches.terms
    // Search and management always address a real session, including a
    // matching version that isn't the group's most recent representative.
    const members = this.workspace.members
    const scoped = members ? this.rows.filter(row => members.has(row.sessionId)) : this.rows
    const active = scoped.filter(row => !this.archived.has(row.sessionId) && !this.undo.hidden.has(row.sessionId))
    const archived = scoped.filter(
      row => this.archived.has(row.sessionId) && !row.blank && row.origin !== "subagent",
    )
    const groupId = (id: string) => this.replies?.drawerGroupId(id) ?? id
    const markerGroup = terms.length ? (id: string) => id : groupId
    const pending = pendingGroups(active, this.attention, markerGroup)
    const listed = active.filter(row => row.origin !== "subagent" && !row.blank)
    const running = listed.filter(row => row.running)
    const unread = new Set(listed.filter(row => this.reads?.unread(row, this.active)).map(row => row.sessionId))
    if (!pending.size && this.filter === "pending") this.filter = undefined
    this.updateFilter("pending", tr("待确认"), pending.size)
    this.updateFilter("running", tr("运行中"), running.length)
    this.updateFilter("unread", tr("未读"), unread.size)
    this.updateFilter("archived", tr("已归档"), archived.length)
    this.filters.hidden = !this.filter && !pending.size && !running.length && !unread.size && !archived.length
    // Choose a representative only from versions matching the selected status.
    let eligible = active
    if (this.filter === "archived") eligible = []
    if (this.filter === "running") eligible = running
    if (this.filter === "unread") eligible = listed.filter(row => unread.has(row.sessionId))
    if (this.filter === "pending") eligible = active.filter(row => pending.has(markerGroup(row.sessionId)))
    const rows = this.matches.results(!terms.length && this.replies ? this.replies.collapse(eligible) : eligible)
    const order = !terms.length && this.folders?.created ? this.folders.order : undefined
    order?.sort(rows)
    const pinned = new Map<string, number>()
    if (!terms.length && this.pinned.length) {
      for (const id of this.pinned) {
        if (members && !members.has(id)) continue
        const key = groupId(id)
        if (!pinned.has(key)) pinned.set(key, pinned.size)
      }
      if (this.filter) {
        const rank = (row: Session) => pinned.get(groupId(row.sessionId)) ?? pinned.size
        rows.sort((a, b) => rank(a.row) - rank(b.row))
      }
    }
    // Archive membership belongs to each physical session, not its version group.
    if (this.filter === "archived" || (!this.filter && terms.length)) {
      const matches = this.matches.results(archived)
      order?.sort(matches)
      rows.push(...matches)
    }
    const items: DrawerItem[] =
      !terms.length && !this.filter
        ? organizeRows(rows, this.folders?.folders ?? [], groupId, pinned, !!members, this.active)
        : rows
    this.deletion?.observe(this.workspace.pending || this.problem ? [] : items, this.archived)
    this.moves.observe(
      this.suspended ? undefined : this.folders,
      this.workspace.pending ? [] : items,
      this.archived,
      this.replies,
    )
    const canRead =
      this.visible && !this.suspended && !this.problem && !this.syncProblem && !this.workspace.pending
    this.folders?.order.observe(order && canRead ? items : [])
    const focused = [...this.results].find(([, button]) => button === document.activeElement)?.[0]
    this.results.clear()
    const focusFolder = this.list.querySelector<HTMLElement>(".session-folder-heading button:focus")
    let restore: HTMLButtonElement | undefined
    const fragment = document.createDocumentFragment()
    const problem = this.problem || this.syncProblem
    if (problem) fragment.append(el("p", "problem", problem))
    if (this.folders?.problem) fragment.append(el("p", "problem", this.folders.problem))
    if (this.workspace.pending) {
      fragment.append(el("p", "muted", tr("正在同步工作区…")))
      this.list.replaceChildren(fragment)
      return
    }
    if (terms.length) fragment.append(this.matches.status())
    if (!items.length && !problem && !this.matches.pending) {
      const hint = el("div", "empty-sessions")
      hint.append(
        icon(History, 21),
        !this.connected
          ? tr("连接后查看历史对话")
          : terms.length
            ? tr("没有匹配的对话")
            : this.refreshButton.disabled
              ? tr("正在加载…")
              : this.filter === "unread"
                ? tr("没有未读对话")
                : this.filter === "running"
                  ? tr("没有运行中的对话")
                  : tr("暂无对话"),
      )
      fragment.append(hint)
    }
    let previous = ""
    for (const entry of items) {
      if ("folder" in entry) {
        const { folder, count, current } = entry
        const toggle = button("", undefined, "session-folder-toggle")
        toggle.dataset.folder = folder.id
        toggle.setAttribute("aria-expanded", String(!folder.collapsed))
        toggle.classList.toggle("contains-current", current && folder.collapsed)
        toggle.append(
          icon(ChevronDown, 14),
          folderMark(folder),
          el("span", "truncate", folder.name),
          el("small", "", String(count)),
        )
        toggle.onclick = () => this.folders?.toggle(folder.id)
        const start = iconButton(tr("在「{0}」中新建对话", folder.name), MessageSquarePlus)
        start.classList.add("session-folder-start")
        start.dataset.folder = folder.id
        if (focusFolder?.dataset.folder === folder.id)
          restore = focusFolder.classList.contains("session-folder-start") ? start : toggle
        start.onclick = () => {
          if (this.suspended || !start.isConnected) return
          this.open("")
          this.newChatFolder.choose(folder.id)
        }
        const heading = el("div", "session-folder-heading")
        heading.append(toggle, start)
        fragment.append(heading)
        previous = ""
        continue
      }
      const { row, snippet, contentOnly, filed } = entry
      const isArchived = this.archived.has(row.sessionId)
      const heading = isArchived
        ? tr("已归档")
        : pinned.has(groupId(row.sessionId))
          ? tr("已置顶")
          : contentOnly
            ? tr("正文匹配")
            : group(order?.time(row) ?? row.updatedAt)
      if (!filed && heading !== previous) {
        fragment.append(el("h3", "", heading))
        previous = heading
      }

      const item = el("div", filed ? "session-row filed" : "session-row")
      const name = row.title || tr("未命名对话")
      const hasPin = filed && pinned.has(groupId(row.sessionId))
      const pick = button("", isArchived ? ArchiveRestore : hasPin ? Pin : MessageSquare)
      if (hasPin) pick.setAttribute("aria-label", tr("置顶 · ") + name)
      if (terms.length) this.results.set(row.sessionId, pick)
      pick.title = [name, row.cwd, row.sessionId].filter(Boolean).join("\n")
      const summary = el("span", "session-summary")
      const title = el("span", "truncate")
      highlight(title, name, terms)
      summary.append(title)
      if (snippet) {
        const preview = el("small")
        preview.title = snippet
        highlight(preview, snippet, terms, true)
        summary.append(preview)
      }
      pick.append(summary)
      item.append(pick)
      if (isArchived) {
        const archive = this.archive
        pick.disabled = !archive
        pick.onclick = () => {
          this.editor = archive?.confirm(
            row.sessionId,
            name,
            id => {
              if (this.filter === "archived") {
                this.filter = undefined
                this.render()
              }
              this.open(id)
            },
            this.deletion,
          )
        }
        fragment.append(item)
        continue
      }
      const attention = pending.get(markerGroup(row.sessionId))
      pick.onclick = () =>
        this.open(this.filter === "pending" && attention ? attention.target.sessionId : row.sessionId)
      if (row.sessionId === this.active) pick.setAttribute("aria-current", "true")
      if (!attention && (row.running || unread.has(row.sessionId))) {
        const dot = el("span", row.running ? "dot online" : "dot unread")
        dot.title = row.running ? tr("运行中") : tr("未读")
        dot.setAttribute("role", "img")
        dot.setAttribute("aria-label", dot.title)
        pick.append(dot)
      }

      const menu = iconButton(tr("管理对话 · {0}", name), Ellipsis)
      menu.onclick = () => this.edit(row)
      if (attention) {
        const { kind, target } = attention
        const label = kind === "approval" ? tr("待确认") : kind === "plan" ? tr("计划待审") : tr("待回答")
        const mark = button(label, undefined, "session-pending")
        mark.title = label + " · " + (target.title || tr("未命名对话"))
        mark.setAttribute("aria-label", mark.title)
        mark.onclick = () => this.open(target.sessionId)
        item.append(mark)
      }
      item.append(menu)
      fragment.append(item)
    }
    this.list.replaceChildren(fragment)
    if (focused) (this.results.get(focused) ?? this.search).focus()
    restore?.focus({ preventScroll: true })
  }

  private edit(session: Session) {
    const folders = this.folders
    this.trackEditor(
      showSessionEditor(session, {
        open: this.open,
        archive: this.undo.action(),
        refresh: () => this.refresh(),
        pin: this.archive?.pins.action([session.sessionId], id => this.replies?.drawerGroupId(id) ?? id),
        move: folders?.ready ? () => this.manageFolders(session) : undefined,
        deletion: this.deletion,
      }),
    )
  }
}
