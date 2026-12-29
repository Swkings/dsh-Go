import type {
  LegacySessionFolders,
  SessionFolder,
} from "../bindings/github.com/Swkings/dsh-Go/internal/desktop/models"
import { api } from "./api"
import { tr } from "./i18n"
import { requestID } from "./requestID"
import type { FolderEdit } from "./sessionFolderEditor"
import { SessionOrder } from "./sessionOrder"
import type { Match } from "./sessionSearch"

type GroupID = (id: string) => string

// Only a single representative is rendered. Older clients could file more than
// one version, so a move must take those physical assignments along together.
export function membership(folders: readonly SessionFolder[], groupID: GroupID) {
  const filed = new Map<string, string[]>()
  const owner = new Map<string, string>()
  for (const folder of folders) {
    for (const id of folder.sessionIds ?? []) {
      const key = groupID(id)
      if (!filed.has(key)) filed.set(key, [])
      filed.get(key)!.push(id)
      if (key === id || !owner.has(key)) owner.set(key, folder.id)
    }
  }
  return {
    folder: (id: string) => owner.get(groupID(id)) ?? "",
    targets: (id: string) => filed.get(groupID(id)) ?? [id],
  }
}

type FolderEntry = { folder: SessionFolder; count: number; current: boolean }
export type DrawerItem = (Match & { filed?: boolean }) | FolderEntry

export function organizeRows(
  rows: Match[],
  folders: readonly SessionFolder[],
  groupID: GroupID,
  pinned: ReadonlyMap<string, number>,
  scoped: boolean,
  active: string,
): DrawerItem[] {
  const { folder } = membership(folders, groupID)
  const top: Match[] = []
  const rest: Match[] = []
  const groups = new Map<string, Match[]>()
  const rank = ({ row }: Match) => pinned.get(groupID(row.sessionId))
  for (const item of rows) {
    const id = folder(item.row.sessionId)
    if (id) {
      if (!groups.has(id)) groups.set(id, [])
      groups.get(id)!.push(item)
    } else if (rank(item) !== undefined) top.push(item)
    else rest.push(item)
  }
  const result: DrawerItem[] = top.sort((a, b) => rank(a)! - rank(b)!)
  for (const folder of folders) {
    const members = groups.get(folder.id) ?? []
    if (!members.length && scoped) continue
    result.push({ folder, count: members.length, current: members.some(m => m.row.sessionId === active) })
    if (!folder.collapsed) {
      // Both groups retain the Host's activity order inside a folder.
      members.sort((a, b) => Number(rank(a) === undefined) - Number(rank(b) === undefined))
      for (const item of members) result.push({ ...item, filed: true })
    }
  }
  return result.concat(rest)
}

export class SessionFolders {
  private scope = ""
  private saving = Promise.resolve()
  private pendingRemoval = new Set<string>()
  private failed = false
  private supported = false
  private refreshNeeded = false
  folders: SessionFolder[] = []
  ready = false

  private loading = Promise.resolve()
  readonly order: SessionOrder
  created = false

  constructor(private changed: () => void) {
    this.order = new SessionOrder(changed)
  }

  setCreated(created: boolean) {
    this.created = created
    this.save()
  }

  load() {
    this.loading = this.read()
    return this.loading
  }

  get importScope() {
    return this.supported && !this.failed && this.ready ? this.scope : ""
  }

  get canImport() {
    return !!this.importScope && !this.folders.length
  }

  refreshImport() {
    if (this.refreshNeeded) this.load()
  }

  previewImport() {
    if (!this.canImport) throw new Error("drawer/unavailable")
    return api.previewLegacySessionFolders(this.scope)
  }

  applyImport(preview: LegacySessionFolders, includeSort: boolean) {
    this.ready = false
    this.changed()
    this.loading = this.applyAndRead(preview, includeSort)
    return this.loading
  }

  private async applyAndRead(preview: LegacySessionFolders, includeSort: boolean) {
    const created = includeSort ? preview.sort === "created" : this.created
    try {
      await api.applyLegacySessionFolders(this.scope, preview.previewId, includeSort)
    } finally {
      // A lost reply can still mean the local archive was updated.
      await this.read()
    }
    const count = this.folders.reduce((n, group) => n + (group.sessionIds?.length ?? 0), 0)
    if (
      !this.ready ||
      this.created !== created ||
      this.folders.length !== preview.folders ||
      count !== preview.sessions
    ) {
      this.ready = false
      this.refreshNeeded = true
      this.changed()
      throw new Error("drawer/unconfirmed")
    }
  }

  private async read() {
    this.refreshNeeded = false
    try {
      const saved = await api.loadSessionFolders()
      if (this.scope && this.scope !== saved.scope) throw new Error("dsh/disconnected")
      this.scope = saved.scope
      this.supported = !!saved.canImport
      this.created = saved.sort === "created"
      this.folders = saved.folders ?? []
    } catch {
      // Initial failure permits temporary edits. After a write, never save over an unread archive.
      if (this.scope) {
        this.refreshNeeded = true
        this.changed()
        return
      }
    }
    this.ready = true
    if (this.pendingRemoval.size) {
      this.unfile(this.pendingRemoval)
      this.pendingRemoval.clear()
    }
    this.changed()
  }

  get problem() {
    if (this.refreshNeeded) return tr("暂时无法核对导入结果，请刷新会话列表。")
    return this.failed ? tr("未能保存文件夹或排序，本次连接仍可使用。") : ""
  }

  flush() {
    if (this.ready || (!this.scope && !this.pendingRemoval.size)) return this.saving
    // The dialog reports import errors. Disconnect only waits for writes to finish.
    const drain = () => this.saving
    return this.loading.then(drain, drain)
  }

  private save() {
    const folders = this.folders
    const created = this.created
    const scope = this.scope
    if (!scope) this.failed = true
    this.changed()
    if (!scope) return
    this.saving = this.saving.then(async () => {
      if (folders !== this.folders || created !== this.created) return
      const failed = this.failed
      try {
        await api.saveSessionFolders({ scope, folders, sort: created ? "created" : "activity" })
        this.failed = false
      } catch {
        this.failed = true
      }
      if (failed !== this.failed) this.changed()
    })
  }

  toggle(id: string) {
    this.folders = this.folders.map(f => (f.id === id ? { ...f, collapsed: !f.collapsed } : f))
    this.save()
  }

  removeSession(id: string) {
    if (!this.ready) this.pendingRemoval.add(id)
    else this.unfile(new Set([id]))
  }

  private unfile(ids: Set<string>) {
    if (!this.folders.some(f => f.sessionIds?.some(id => ids.has(id)))) return
    this.folders = assign(this.folders, ids, "")
    this.save()
  }

  moveSessions(edit: FolderEdit, ids: readonly string[]) {
    // A version group can have physical entries in several different folders.
    // Keep the immutable assignments, including their order, for one undo.
    const before = this.folders
    this.change(edit, ids)
    const after = this.folders
    return () => {
      if (this.folders !== after) return
      this.folders = edit.kind === "create" ? [{ ...after[0], sessionIds: [] }, ...before] : before
      this.save()
    }
  }

  change(edit: FolderEdit, target: readonly string[] = []) {
    const folders = this.folders.slice()
    switch (edit.kind) {
      case "create": {
        const { name, tint, emoji } = edit
        const id = requestID()
        folders.unshift({ id, name, tint, emoji, collapsed: false, sessionIds: [] })
        this.folders = assign(folders, new Set(target), id)
        break
      }
      case "assign":
        this.folders = assign(folders, new Set(target), edit.id)
        break
      case "edit": {
        const { id, name, tint, emoji } = edit
        this.folders = folders.map(f => (f.id === id ? { ...f, name, tint, emoji } : f))
        break
      }
      case "delete":
        this.folders = folders.filter(f => f.id !== edit.id)
        break
      case "move": {
        const index = folders.findIndex(f => f.id === edit.id)
        const [folder] = folders.splice(index, 1)
        folders.splice(index + edit.delta, 0, folder)
        this.folders = folders
        break
      }
    }
    this.save()
  }
}

function assign(folders: SessionFolder[], ids: Set<string>, destination: string) {
  return folders.map(folder => {
    const sessionIds = (folder.sessionIds ?? []).filter(id => !ids.has(id))
    if (folder.id === destination) sessionIds.unshift(...ids)
    return { ...folder, sessionIds }
  })
}
