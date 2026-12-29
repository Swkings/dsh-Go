import { api } from "./api"
import { tr } from "./i18n"
import { maskSecrets } from "./privacy"
import { el, notify } from "./ui"
import type { Workspace } from "./workspaceFeed"

type Choice = (id: string, label: string, pending: boolean) => void

export class WorkspacePicker {
  readonly root = el("select", "session-workspace")
  private spaces?: ReadonlyMap<string, Workspace>
  private selected = ""
  private currentID = ""
  private scope = ""
  private loading = false
  private edited = false
  private saving = Promise.resolve()
  private owner = 0
  members?: Set<string>

  constructor(
    private choose: Choice,
    private render: () => void,
  ) {
    this.root.hidden = true
    this.root.onchange = () => this.select(this.root.value)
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

  get pending() {
    return (!this.edited && this.loading) || (!!this.selected && !this.spaces)
  }

  reset(connected: boolean) {
    const owner = ++this.owner
    this.scope = this.selected = this.currentID = ""
    this.loading = connected
    this.edited = false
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
      if (!this.edited) this.selected = saved.workspaceId
    } catch {
      // A temporary pairing or unavailable keyring still allows an in-memory selection.
    }
    if (owner !== this.owner) return
    this.loading = false
    this.apply()
  }

  private save() {
    const owner = this.owner
    const workspaceId = this.selected
    this.saving = this.saving.then(async () => {
      const scope = this.scope
      if (!scope || owner !== this.owner || workspaceId !== this.selected) return
      try {
        await api.saveWorkspaceSelection({ scope, workspaceId })
      } catch {
        if (scope === this.scope) notify(tr("未能保存工作区选择，本次连接仍可使用。"))
      }
    })
  }

  flush() {
    return this.edited ? this.saving : Promise.resolve()
  }

  setWorkspaces(spaces: ReadonlyMap<string, Workspace>) {
    this.spaces = spaces
    this.relabel()
    this.apply()
  }

  relabel() {
    this.root.setAttribute("aria-label", tr("工作区"))
    this.root.hidden = !this.spaces?.size
    this.root.replaceChildren(new Option(tr("全部对话"), ""))
    if (!this.spaces) return
    for (const { workspaceId, title, path } of this.spaces.values()) {
      const label = maskSecrets(title && title !== path ? title + " · " + path : path)
      this.root.append(new Option(label, workspaceId))
    }
    if (this.spaces.has(this.selected)) this.root.value = this.selected
  }

  private apply() {
    if (this.pending) {
      this.members = new Set()
      this.choose("", tr("正在同步工作区…"), true)
    } else {
      const selected = this.spaces?.get(this.selected)
      if (this.selected && !selected) {
        // A missing item on the first baseline can be a temporary host
        // limitation. Forget only a workspace that actually disappeared.
        const removed = this.currentID === this.selected
        this.selected = ""
        if (removed) {
          this.edited = true
          this.save()
          notify(tr("目标工作区已移除，请重新选择。"))
        }
      }
      this.currentID = this.selected
      this.members = selected ? new Set(selected.sessionIds) : undefined
      this.root.value = this.selected
      this.choose(this.selected, selected ? this.root.selectedOptions[0].text : "", false)
    }
    this.render()
  }
}
