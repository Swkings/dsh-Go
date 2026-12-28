import type { SessionFolder } from "../bindings/github.com/Swkings/dsh-Go/internal/desktop/models"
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

  private async read() {
    try {
      const saved = await api.loadSessionFolders()
      this.scope = saved.scope
      this.created = saved.sort === "created"
      this.folders = saved.folders ?? []
    } catch {
      // Do not overwrite the existing archive if the keyring could not open it.
    }
    this.ready = true
    if (this.pendingRemoval.size) {
      this.unfile(this.pendingRemoval)
      this.pendingRemoval.clear()
    }
    this.changed()
  }

  get problem() {
    return this.failed ? tr("未能保存文件夹或排序，本次连接仍可使用。") : ""
  }

  flush() {
    return this.pendingRemoval.size ? this.loading.then(() => this.saving) : this.saving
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
