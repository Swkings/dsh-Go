import { api } from "./api"
import { tr } from "./i18n"

type Group = (id: string) => string
export type PinAction = {
  label: string
  run: (visible: () => boolean) => Promise<string | undefined>
}

// The workspace page operates on physical sessions. The drawer represents all
// versions as one chat and must undo every existing pin in the selected group.
function targets(ids: string[], pins: Set<string>, group?: Group) {
  if (!group && ids.length === 1) return { ids, pin: !pins.has(ids[0]) }
  group ??= id => id
  const selected = new Map(ids.map(id => [group(id), id]))
  const existing = new Map<string, string[]>()
  for (const id of pins) {
    const key = group(id)
    if (!selected.has(key)) continue
    if (!existing.has(key)) existing.set(key, [])
    existing.get(key)!.push(id)
  }
  const pending = [...selected].filter(([key]) => !existing.has(key)).map(([, id]) => id)
  if (pending.length) return { ids: pending, pin: true }
  return { ids: [...selected.keys()].flatMap(key => existing.get(key)!), pin: false }
}

export class SessionPins {
  private list?: { pins: Set<string>; archived: Set<string> }

  constructor(
    private connection: Promise<string>,
    private current: () => boolean,
  ) {}

  // Only a complete workspace subscription can enable these controls.
  sync(pins?: string[], archived?: string[]) {
    this.list = pins ? { pins: new Set(pins), archived: new Set(archived) } : undefined
  }

  get pinned(): ReadonlySet<string> | undefined {
    return this.list?.pins
  }

  action(ids: string[], group?: Group): PinAction | undefined {
    const plan = () => {
      const list = this.list
      if (!list || !ids.length || ids.some(id => list.archived.has(id))) return
      return targets(ids, list.pins, group)
    }
    const change = plan()
    if (!change) return
    return {
      label: change.pin ? tr("置顶") : tr("取消置顶"),
      run: async visible => {
        const connection = await this.connection
        if (!this.current() || !visible()) return
        // Selection, versions or pins can change with the dialog still open.
        const latest = plan()
        if (
          !latest ||
          latest.pin !== change.pin ||
          latest.ids.length !== change.ids.length ||
          latest.ids.some((id, i) => id !== change.ids[i])
        )
          return tr("置顶列表已变化，请重新选择对话。")
        const total = change.ids.length
        let confirmed = 0
        try {
          if (connection) confirmed = await api.setSessionsPinned(connection, change.ids, change.pin)
        } catch {
          // A missing reply may follow a partial write. Do not replay it.
        }
        if (!this.current() || !visible()) return
        if (confirmed !== total)
          return tr("置顶设置已确认 {0} 项，{1} 项未确认。请核对列表。", confirmed, total - confirmed)
        return change.pin ? tr("已置顶 {0} 个对话", total) : tr("已取消置顶 {0} 个对话", total)
      },
    }
  }
}
