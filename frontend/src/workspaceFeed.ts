import { subscribe } from "./api"
import type { SessionArchive } from "./sessionArchive"

export interface Workspace {
  workspaceId: string
  path: string
  title: string
  sessionIds: string[]
  createdAt?: string
}

type Frame =
  | {
      type: "baseline" | "replace"
      value: { items: Workspace[]; archivedSessionIds?: string[]; pinnedSessionIds?: string[] }
    }
  | { type: "upsert"; workspace: Workspace }
  | { type: "remove"; workspaceId: string }
  | { type: "order"; workspaceIds: string[] }
  | { type: "pinned"; pinnedSessionIds: string[] }
  | { type: "archived"; archivedSessionIds: string[] }

// The drawer and the workspace page must agree even while the page is closed.
export class WorkspaceFeed {
  readonly spaces = new Map<string, Workspace>()
  pinned: string[] = []
  archived: string[] = []
  archive?: SessionArchive
  loaded = false
  error = ""
  private stop?: () => void
  private page?: () => void

  constructor(
    private organize: (pinned: string[], archived: string[]) => void,
    private changed?: (spaces: ReadonlyMap<string, Workspace>) => void,
  ) {}

  reset(connected: boolean, archive?: SessionArchive) {
    this.stop?.()
    this.stop = undefined
    this.spaces.clear()
    this.pinned = []
    this.archived = []
    this.archive?.pins.sync()
    this.archive = archive
    this.loaded = false
    this.error = ""
    if (connected) this.follow()
  }

  registered(workspace: Workspace) {
    // A follow frame can beat the create response and already include newer sessions.
    if (this.spaces.has(workspace.workspaceId)) return
    this.spaces.set(workspace.workspaceId, workspace)
    this.changed?.(this.spaces)
    this.page?.()
  }

  unregistered(id: string) {
    if (!this.spaces.delete(id)) return
    this.changed?.(this.spaces)
    this.page?.()
  }

  watch(render: () => void) {
    this.page = render
    if (this.error) this.follow()
    if (this.loaded || this.error) render()
    return () => {
      this.page = undefined
    }
  }

  private follow() {
    this.error = ""
    const stop = subscribe<Frame>(
      "workspace/follow",
      {},
      frame => {
        if (this.stop !== stop) return
        switch (frame.type) {
          case "baseline":
          case "replace":
            this.loaded = true
            this.spaces.clear()
            for (const w of frame.value.items) this.spaces.set(w.workspaceId, w)
            this.archived = frame.value.archivedSessionIds ?? []
            this.pinned = frame.value.pinnedSessionIds ?? []
            break
          case "upsert":
            this.spaces.set(frame.workspace.workspaceId, frame.workspace)
            break
          case "remove":
            this.spaces.delete(frame.workspaceId)
            break
          case "pinned":
            this.pinned = frame.pinnedSessionIds
            break
          case "archived":
            this.archived = frame.archivedSessionIds
            break
          case "order": {
            const ordered = new Map(this.spaces)
            this.spaces.clear()
            for (const id of frame.workspaceIds) {
              const workspace = ordered.get(id)
              if (workspace) this.spaces.set(id, workspace)
            }
            for (const [id, w] of ordered) if (!this.spaces.has(id)) this.spaces.set(id, w)
            break
          }
          default:
            return
        }
        if (frame.type !== "upsert" && frame.type !== "remove" && frame.type !== "order") {
          this.archive?.pins.sync(this.pinned, this.archived)
          this.organize(this.pinned, this.archived)
        }
        if (frame.type !== "pinned" && frame.type !== "archived") this.changed?.(this.spaces)
        this.page?.()
      },
      message => {
        if (this.stop !== stop) return
        this.archive?.pins.sync()
        this.error = message
        if (!this.loaded) this.changed?.(this.spaces)
        this.page?.()
      },
    )
    this.stop = stop
  }
}
