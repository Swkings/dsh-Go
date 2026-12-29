import { api } from "./api"
import { tr } from "./i18n"
import { maskSecrets } from "./privacy"
import { el, notify } from "./ui"
import type { Workspace } from "./workspaceFeed"
import { emptyLayout, parentFolder, workspaceLabel, workspaceSections } from "./workspaceOrganization"
import { WorkspaceSearch } from "./workspaceSearch"

type Choice = (id: string, label: string, pending: boolean) => void

export class WorkspacePicker {
  readonly root = el("select", "session-workspace")
  readonly container = el("div", "workspace-switcher")
  private search = new WorkspaceSearch(this)
  private selected = ""
  private scope = ""
  private edited = false
  private organized = false
  private supportsImport = false
  private removed = new Set<string>()
  private saving = Promise.resolve()
  private owner = 0
  spaces?: ReadonlyMap<string, Workspace>
  loading = false
  localMobile = false
  layout = emptyLayout()
  onLayoutChanged?: () => void
  members?: Set<string>

  constructor(
    private choose: Choice,
    private render: () => void,
  ) {
    this.root.hidden = this.search.button.hidden = true
    this.root.onchange = () => this.select(this.root.value)
    this.container.append(this.root, this.search.button)
  }

  select(id: string) {
    if (id && !this.spaces?.has(id)) return false
    if (id === this.selected && !this.pending) return true
    this.edited = true
    this.selected = id
    this.apply()
    this.save()
    return true
  }

  togglePin(id: string) {
    if (this.loading || !this.spaces?.has(id)) return
    const { pinned } = this.layout
    this.layout.pinned = pinned.includes(id) ? pinned.filter(w => w !== id) : [id, ...pinned]
    this.updateLayout()
  }

  setGroup(id: string, group: string) {
    if (this.loading || !this.spaces?.has(id)) return
    const name = group.trim()
    if (name) this.layout.groups.set(id, name)
    else this.layout.groups.delete(id)
    this.updateLayout()
  }

  added(id: string, path: string) {
    const parent = parentFolder(path)
    if (parent && maskSecrets(parent) === parent) {
      this.layout.recent = [...new Set([parent, ...this.layout.recent])].slice(0, 4)
      this.organized = true
    }
    if (id === this.selected && !this.pending) this.save()
    else this.select(id)
  }

  private updateLayout() {
    this.organized = true
    this.relabel()
    this.onLayoutChanged?.()
    this.save()
  }

  get pending() {
    return (!this.edited && this.loading) || (!!this.selected && !this.spaces)
  }

  reset(connected: boolean) {
    const owner = ++this.owner
    this.scope = this.selected = ""
    this.loading = connected
    this.edited = this.organized = this.supportsImport = false
    this.layout = emptyLayout()
    this.removed.clear()
    this.spaces = undefined
    this.saving = Promise.resolve()
    this.relabel()
    this.apply()
    if (connected) this.saving = this.load(owner)
  }

  private async load(owner: number) {
    try {
      const saved = await api.loadWorkspaceSelection()
      if (owner !== this.owner) return
      this.scope = saved.scope
      this.supportsImport = !!saved.canImport
      if (!this.edited) this.selected = saved.workspaceId
      const org = saved.organization
      this.layout.pinned = org?.pinned ?? []
      for (const [id, name] of Object.entries(org?.groups ?? {})) if (name) this.layout.groups.set(id, name)
      this.layout.recent = [...new Set([...this.layout.recent, ...(org?.recent ?? [])])].slice(0, 4)
    } catch {
      // A temporary pairing or unavailable keyring still allows an in-memory selection.
    }
    if (owner !== this.owner) return
    this.loading = false
    this.forgetRemoved()
    this.relabel()
    this.apply()
    this.onLayoutChanged?.()
  }

  get importScope() {
    return this.supportsImport && !this.loading && !this.layout.pinned.length && !this.layout.groups.size
      ? this.scope
      : ""
  }

  async applyImport(scope: string, previewId: string) {
    if (!scope || this.importScope !== scope) throw new Error("drawer/expired")
    this.loading = true
    const result = this.saving.then(async () => {
      if (scope !== this.scope) throw new Error("drawer/expired")
      const org = await api.applyLegacyWorkspaceOrganization(scope, previewId)
      if (scope !== this.scope) throw new Error("drawer/expired")
      if (!org) throw new Error("workspace-import/unconfirmed")
      this.layout.pinned = org.pinned ?? []
      for (const [id, name] of Object.entries(org.groups ?? {})) if (name) this.layout.groups.set(id, name)
    })
    // Only the caller reports this error. Later saves still run in order.
    this.saving = result.catch(() => {})
    try {
      await result
    } finally {
      if (scope === this.scope) {
        this.loading = false
        this.forgetRemoved()
        this.relabel()
        this.apply()
        this.onLayoutChanged?.()
      }
    }
  }

  private save() {
    const owner = this.owner
    const workspaceId = this.selected
    this.saving = this.saving.then(async () => {
      const scope = this.scope
      if (!scope || owner !== this.owner || workspaceId !== this.selected) return
      const { pinned, groups, recent } = this.layout
      try {
        await api.saveWorkspaceSelection({
          scope,
          workspaceId,
          ...(this.organized ? { organization: { pinned, groups: Object.fromEntries(groups), recent } } : {}),
        })
      } catch {
        if (scope === this.scope)
          notify(
            this.organized
              ? tr("未能保存工作区设置，本次连接仍可使用。")
              : tr("未能保存工作区选择，本次连接仍可使用。"),
          )
      }
    })
  }

  async flush() {
    // A removal during restore or import can queue another write after readback.
    if (this.loading && (this.scope || this.removed.size)) await this.saving
    if (this.edited || this.organized) await this.saving
  }

  setWorkspaces(spaces: ReadonlyMap<string, Workspace>) {
    // The feed edits one live Map. Keep the previous ids to distinguish a
    // real removal from a first baseline that simply omits a saved workspace.
    if (this.spaces) for (const id of this.spaces.keys()) if (!spaces.has(id)) this.removed.add(id)
    this.spaces = new Map(spaces)
    if (!this.loading) this.forgetRemoved()
    this.relabel()
    this.apply()
  }

  private forgetRemoved() {
    if (!this.removed.size) return
    const { pinned, groups } = this.layout
    this.layout.pinned = pinned.filter(id => !this.removed.has(id))
    let changed = this.layout.pinned.length !== pinned.length
    for (const id of this.removed) if (groups.delete(id)) changed = true
    if (changed) this.organized = true
    if (this.removed.has(this.selected) && !(this.edited && this.spaces?.has(this.selected))) {
      this.edited = true
      this.selected = ""
      changed = true
      notify(tr("目标工作区已移除，请重新选择。"))
    }
    this.removed.clear()
    if (changed) this.save()
  }

  relabel() {
    this.root.setAttribute("aria-label", tr("工作区"))
    this.root.hidden = this.container.hidden = !this.spaces?.size
    this.root.replaceChildren(new Option(tr("全部对话"), ""))
    if (this.spaces) {
      for (const { title, items } of workspaceSections(this.spaces, this.layout)) {
        const group = el("optgroup")
        group.label = title
        if (title) this.root.append(group)
        const parent = title ? group : this.root
        for (const w of items) parent.append(new Option(workspaceLabel(w, this.localMobile), w.workspaceId))
      }
      if (this.spaces.has(this.selected)) this.root.value = this.selected
    }
    this.search.update()
  }

  private apply() {
    if (this.pending) {
      this.members = new Set()
      this.choose("", tr("正在同步工作区…"), true)
    } else {
      const selected = this.spaces?.get(this.selected)
      this.members = selected ? new Set(selected.sessionIds) : undefined
      this.root.value = selected?.workspaceId ?? ""
      this.choose(this.root.value, selected ? this.root.selectedOptions[0].text : "", false)
    }
    this.render()
  }
}
