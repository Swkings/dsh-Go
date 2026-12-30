import type { Session } from "./api"
import type { Workspace } from "./workspaceFeed"

// A workspace with no known session uses its creation time. Keep the Host's
// order for ties, independent of pinning or the drawer's active filter.
export function recentWorkspace(spaces: Iterable<Workspace>, rows: Pick<Session, "sessionId" | "updatedAt">[]) {
  const dates = new Map(rows.map(row => [row.sessionId, row.updatedAt]))
  let newest: Workspace | undefined
  let latest = -Infinity
  for (const space of spaces) {
    let time: number | undefined
    for (const id of space.sessionIds) {
      const at = dates.get(id)
      if (at !== undefined && (time === undefined || at > time)) time = at
    }
    time ??= (space.createdAt && Date.parse(space.createdAt)) || 0
    if (time > latest) {
      newest = space
      latest = time
    }
  }
  return newest
}

// One instance per remote connection. Neither list alone establishes a
// destination. Like the Dart client, stop waiting after three seconds.
export class RemoteWorkspace {
  private rows?: Session[] | null
  private spaces?: ReadonlyMap<string, Workspace> | null
  private selected?: Workspace
  private resolve?: () => void
  private ready = new Promise<void>(done => {
    this.resolve = done
  })

  constructor(private changed: (workspace?: Workspace) => void) {}

  sessions(rows: Session[] | null) {
    this.rows = rows
    this.update()
  }

  registry(spaces: ReadonlyMap<string, Workspace> | null) {
    this.spaces = spaces
    this.update()
  }

  private update() {
    this.selected = this.rows && this.spaces ? recentWorkspace(this.spaces.values(), this.rows) : undefined
    if (this.rows === null || this.spaces === null || (this.rows && this.spaces)) {
      this.resolve?.()
      this.resolve = undefined
    }
    this.changed(this.selected)
  }

  async destination() {
    if (!this.resolve) return this.selected?.workspaceId ?? ""
    let timer: number | undefined
    await Promise.race([
      this.ready,
      new Promise<void>(done => {
        timer = window.setTimeout(done, 3000)
      }),
    ])
    window.clearTimeout(timer)
    return this.selected?.workspaceId ?? ""
  }
}
