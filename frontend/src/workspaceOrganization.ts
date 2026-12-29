import { tr } from "./i18n"
import { maskSecrets } from "./privacy"
import type { Workspace } from "./workspaceFeed"

export interface WorkspaceLayout {
  pinned: string[]
  groups: Map<string, string>
  recent: string[]
}

export function emptyLayout(): WorkspaceLayout {
  return { pinned: [], groups: new Map(), recent: [] }
}

export function parentFolder(path: string) {
  const trimmed = path.length > 1 ? path.replace(/\/$/, "") : path
  const cut = trimmed.lastIndexOf("/")
  if (cut < 0 || trimmed === "/") return
  return trimmed.slice(0, cut) || "/"
}

export function displayFolder(path: string, localMobile: boolean) {
  if (!localMobile) return path
  if (path === "/sdcard" || path.startsWith("/sdcard/")) return tr("手机存储") + path.slice(7)
  if (path === "/root" || path.startsWith("/root/")) return "~" + path.slice(5)
  return path
}

export function workspaceTitle({ title, path }: Workspace) {
  const name = title.trim()
  if (name === "default-workspace") return tr("默认工作区")
  return name || path.split("/").filter(Boolean).at(-1) || path
}

export function workspaceLabel(workspace: Workspace, localMobile: boolean) {
  const { path } = workspace
  const title = workspaceTitle(workspace)
  const shown = displayFolder(path, localMobile)
  return maskSecrets(title && title !== path ? title + " · " + shown : shown)
}

// First partition the Host order, then filter. A hidden first match must
// not move the remaining group behind a different group.
export function workspaceSections(
  spaces: ReadonlyMap<string, Workspace>,
  layout: WorkspaceLayout,
  query = "",
  localMobile = false,
) {
  const pinned = new Set(layout.pinned)
  const first: Workspace[] = []
  const groups = new Map<string, Workspace[]>()
  const rest: Workspace[] = []
  for (const w of spaces.values()) {
    const name = layout.groups.get(w.workspaceId)
    if (pinned.has(w.workspaceId)) first.push(w)
    else if (name) {
      if (!groups.has(name)) groups.set(name, [])
      groups.get(name)!.push(w)
    } else rest.push(w)
  }
  const sections = [
    { title: tr("已置顶"), items: first },
    ...Array.from(groups, ([title, items]) => ({ title, items })),
    { title: first.length || groups.size ? tr("其他") : "", items: rest },
  ]
  const match = query.trim().toLowerCase()
  if (match) {
    for (const section of sections) {
      section.items = section.items.filter(w =>
        [workspaceTitle(w), w.path, displayFolder(w.path, localMobile), layout.groups.get(w.workspaceId)].some(
          value => value && maskSecrets(value).toLowerCase().includes(match),
        ),
      )
    }
  }
  return sections.filter(section => section.items.length)
}
