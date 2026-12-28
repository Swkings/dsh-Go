import { api, type Session } from "./api"
import { tr } from "./i18n"
import { el } from "./ui"
import type { DrawerItem } from "./sessionFolders"
import type { Match } from "./sessionSearch"

export function orderChoice(created: boolean, choose: (created: boolean) => void) {
  const panel = el("fieldset", "session-sort")
  panel.append(el("legend", "", tr("对话排序")))
  for (const [value, title] of [
    ["activity", tr("最近活动")],
    ["created", tr("创建时间")],
  ]) {
    const radio = el("input")
    radio.type = "radio"
    radio.name = "session-order"
    radio.value = value
    radio.checked = (value === "created") === created
    radio.onchange = () => choose(value === "created")
    const label = el("label")
    label.append(radio, title)
    panel.append(label)
  }
  panel.append(el("small", "muted", tr("创建时间取自主机的首条记录。时间未知时，按最近活动排列。")))
  return panel
}

export class SessionOrder {
  private times = new Map<string, number>()
  private waiting = new Set<string>()
  private reading = false
  private connection = ""

  constructor(private changed: () => void) {}

  time(row: Session) {
    return this.times.get(row.sessionId) || row.updatedAt
  }

  sort(rows: Match[]) {
    rows.sort(({ row: a }, { row: b }) => {
      const byTime = this.time(b) - this.time(a)
      return byTime || (a.sessionId === b.sessionId ? 0 : a.sessionId < b.sessionId ? -1 : 1)
    })
  }

  // Replace the queue on each projection. A workspace or visibility change
  // must not start new history requests for rows that have just disappeared.
  observe(items: DrawerItem[]) {
    this.waiting.clear()
    for (const item of items) {
      if ("row" in item && !this.times.has(item.row.sessionId)) this.waiting.add(item.row.sessionId)
    }
    if (this.waiting.size && !this.reading) void this.read()
  }

  private async read() {
    this.reading = true
    try {
      this.connection ||= await api.promptConnection()
      while (this.waiting.size) {
        // Short batches let the first screen reorder without waiting for a long history.
        const ids: string[] = []
        for (const id of this.waiting) {
          ids.push(id)
          if (ids.length === 16) break
        }
        const times = await api.sessionCreatedAt(this.connection, ids)
        let visible = false
        for (const id of ids) {
          const at = times?.[id] ?? 0
          this.times.set(id, at)
          if (this.waiting.delete(id) && at) visible = true
        }
        if (visible) this.changed()
      }
    } catch {
      // No new connection may supply timestamps for this inventory.
      this.waiting.clear()
    } finally {
      this.reading = false
    }
  }
}
