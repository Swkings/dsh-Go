import { tr } from "./i18n"
import { ArchiveRestore, Ellipsis, GitFork, History, MessageSquare, RefreshCw, Search, Trash2 } from "lucide"
import { api, subscribe, type Session } from "./api"
import { reportFork } from "./fork"
import type { Workspace } from "./workspaceFeed"
import type { ReplyIndex } from "./replyIndex"
import { maskSecrets } from "./privacy"
import { pendingGroups, type SessionAttention } from "./sessionAttention"
import type { SessionArchive } from "./sessionArchive"
import { SessionReads } from "./sessionReads"
import { highlight, SessionSearch } from "./sessionSearch"
import { button, el, errorText, icon, iconButton, setIconTitle, modal, notify } from "./ui"

type Filter = "pending" | "running" | "unread" | "archived"

type SessionUpdate =
  | { type: "ready" | "sessions" }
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
  private workspace = el("select", "session-workspace")
  private spaces: ReadonlyMap<string, Workspace> = new Map()
  private members?: Set<string>
  private search = el("input")
  private matches = new SessionSearch(() => this.render())
  private results = new Map<string, HTMLButtonElement>()
  private composing = false
  private suspended = false
  private list = el("div", "session-list")
  private refreshButton = iconButton(tr("刷新会话"), RefreshCw)
  private rows: Session[] = []
  private pinned: string[] = []
  private archived = new Set<string>()
  private archive?: SessionArchive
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
    private choose?: (id: string, label: string) => void,
  ) {
    const header = el("div", "sessions-head")
    header.append(el("h2"), this.refreshButton)
    this.refreshButton.onclick = () => {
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
    this.workspace.onchange = () => {
      this.list.scrollTop = 0
      this.applyWorkspace()
    }
    this.root.append(header, this.workspace, input, this.filters, this.list)
    this.relabel()
  }
  relabel() {
    this.root.querySelector("h2")!.textContent = tr("最近对话")
    setIconTitle(this.refreshButton, tr("刷新会话"))
    this.workspace.setAttribute("aria-label", tr("工作区"))
    this.setWorkspaces(this.spaces)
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
    this.matches.set("")
  }

  resumeSearch() {
    this.suspended = false
    if (this.search.value) this.updateSearch()
  }

  focus() {
    this.search.focus()
    this.search.select()
  }

  setVisible(visible: boolean) {
    this.visible = visible
    if (visible) {
      this.observe()
      this.render()
    }
  }

  private observe() {
    this.reads?.observe(this.rows, this.visible ? this.active : "")
  }

  select(id: string) {
    this.active = id
    this.observe()
    this.render()
  }

  get current() {
    return this.rows.find(s => s.sessionId === this.active)
  }

  get sessionIDs() {
    return new Set(this.rows.map(row => row.sessionId))
  }

  setWorkspaces(spaces: ReadonlyMap<string, Workspace>) {
    const previous = this.workspace.value
    this.spaces = spaces
    this.workspace.hidden = !spaces.size
    this.workspace.replaceChildren(new Option(tr("全部对话"), ""))
    for (const { workspaceId, title, path } of spaces.values()) {
      const label = maskSecrets(title && title !== path ? title + " · " + path : path)
      this.workspace.append(new Option(label, workspaceId))
    }
    if (previous && spaces.has(previous)) this.workspace.value = previous
    else if (previous) notify(tr("目标工作区已移除，请重新选择。"))
    if (previous) this.applyWorkspace()
  }

  private applyWorkspace() {
    const selected = this.spaces.get(this.workspace.value)
    this.members = selected ? new Set(selected.sessionIds) : undefined
    const label = selected ? this.workspace.selectedOptions[0].text : ""
    this.choose?.(this.workspace.value, label)
    this.render()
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
    this.stop?.()
    this.stop = undefined
    this.syncProblem = ""
    window.clearTimeout(this.pendingRefresh)
    this.editor?.close()
    this.editor = undefined
    this.connected = connected
    this.version++
    this.attention = {}
    this.filter = undefined
    this.reads = undefined
    this.rows = []
    this.pinned = []
    this.archived.clear()
    if (this.workspace.value) this.choose?.("", "")
    this.workspace.value = ""
    this.setWorkspaces(new Map())
    this.archive = archive
    this.replies = undefined
    this.active = ""
    this.problem = ""
    this.composing = false
    this.search.value = ""
    this.matches.set("")
    this.search.parentElement!.hidden = !connected
    this.refreshButton.hidden = !connected
    if (connected) {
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
        .map(row => ({ ...row, title: maskSecrets(row.title), cwd: maskSecrets(row.cwd || "") }))
        .sort((a, b) => b.updatedAt - a.updatedAt)
      this.problem = ""
      this.observe()
      this.changed()
    } catch (e) {
      if (version === this.version) this.problem = errorText(e)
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

  private render() {
    const terms = this.matches.terms
    // Search and management always address a real session, including a
    // matching version that isn't the group's most recent representative.
    const members = this.members
    const scoped = members ? this.rows.filter(row => members.has(row.sessionId)) : this.rows
    const active = scoped.filter(row => !this.archived.has(row.sessionId))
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
    const pinned = new Map<string, number>()
    if (!terms.length && this.pinned.length) {
      for (const id of this.pinned) {
        if (this.members && !this.members.has(id)) continue
        const key = groupId(id)
        if (!pinned.has(key)) pinned.set(key, pinned.size)
      }
      const rank = (row: Session) => pinned.get(groupId(row.sessionId)) ?? pinned.size
      rows.sort((a, b) => rank(a.row) - rank(b.row))
    }
    // Archive membership belongs to each physical session, not its version group.
    if (this.filter === "archived" || (!this.filter && terms.length)) rows.push(...this.matches.results(archived))
    const focused = [...this.results].find(([, button]) => button === document.activeElement)?.[0]
    this.results.clear()
    const fragment = document.createDocumentFragment()
    const problem = this.problem || this.syncProblem
    if (problem) fragment.append(el("p", "problem", problem))
    if (terms.length) fragment.append(this.matches.status())
    if (!rows.length && !problem && !this.matches.pending) {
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
    for (const { row, snippet, contentOnly } of rows) {
      const isArchived = this.archived.has(row.sessionId)
      const heading = isArchived
        ? tr("已归档")
        : pinned.has(groupId(row.sessionId))
          ? tr("已置顶")
          : contentOnly
            ? tr("正文匹配")
            : group(row.updatedAt)
      if (heading !== previous) fragment.append(el("h3", "", heading))
      previous = heading

      const item = el("div", "session-row")
      const name = row.title || tr("未命名对话")
      const pick = button("", isArchived ? ArchiveRestore : MessageSquare)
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
          this.editor = archive?.confirm(row.sessionId, name, id => {
            if (this.filter === "archived") {
              this.filter = undefined
              this.render()
            }
            this.open(id)
          })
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
  }

  private async edit(session: Session) {
    const dialog = modal(tr("管理对话"))
    this.editor = dialog
    dialog.addEventListener("close", () => {
      if (this.editor === dialog) this.editor = undefined
    })
    const form = el("form", "session-form")
    const title = el("input")
    title.value = session.title || ""
    title.placeholder = tr("对话标题")
    title.setAttribute("aria-label", title.placeholder)
    title.required = true
    const problem = el("p", "problem")
    problem.setAttribute("role", "alert")
    const actions = el("div", "actions")
    const save = button(tr("保存"), undefined, "primary")
    save.type = "submit"
    actions.append(save)
    form.append(title, el("code", "", session.cwd || session.sessionId), problem, actions)
    dialog.append(form)
    dialog.showModal()
    title.select()

    async function run(action: () => Promise<void>) {
      if (!dialog.open) return
      for (const b of actions.querySelectorAll("button")) b.disabled = true
      try {
        await action()
        dialog.close()
      } catch (e) {
        problem.textContent = errorText(e)
        for (const b of actions.querySelectorAll("button")) b.disabled = false
      }
    }
    form.onsubmit = e => {
      e.preventDefault()
      const text = title.value.trim()
      if (!text) {
        problem.textContent = tr("请输入对话标题")
        return
      }
      void run(async () => {
        await api.rename(session.sessionId, text)
        await this.refresh()
      })
    }
    if (session.origin !== "subagent") {
      const fork = button(tr("分叉对话"), GitFork)
      fork.title = tr("保留原对话，从最近已结束的回合创建新对话")
      actions.prepend(fork)
      fork.onclick = () =>
        run(async () => {
          const result = await api.fork(session.sessionId, null)
          if (!dialog.open) return
          this.open(result.sessionId)
          void this.refresh()
          reportFork(result)
        })
    }
    try {
      if (!(await api.canDelete()) || !dialog.open) return
      const remove = button(tr("删除"), Trash2, "danger")
      actions.prepend(remove)
      remove.onclick = () => {
        const confirm = button(tr("确认删除"), Trash2, "danger")
        form.replaceChildren(
          el("p", "", tr("从主机永久删除「{0}」？此操作无法撤销。", session.title || session.sessionId)),
          problem,
          actions,
        )
        actions.replaceChildren(confirm)
        confirm.onclick = () =>
          run(async () => {
            await api.delete(session.sessionId)
            if (!dialog.open) return
            this.removed(session.sessionId)
            await this.refresh()
            notify(tr("已删除对话"))
          })
      }
    } catch (e) {
      problem.textContent = errorText(e)
    }
  }
}
