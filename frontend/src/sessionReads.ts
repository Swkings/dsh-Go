import { api, type Session } from "./api"
import { tr } from "./i18n"
import { showPreferenceImport } from "./preferenceImport"

// All times come from the host. An explicitly viewed older chat can become
// unread even if its update still predates the first inventory's newest row.
export class SessionReads {
  private baseline: number | null = null
  private seen = new Map<string, number>()
  private scope = ""
  private saving = Promise.resolve()
  private loaded = false
  private dirty = false

  async load() {
    try {
      const saved = await api.loadSessionSeen()
      this.scope = saved.scope
      if (saved.baseline !== null) {
        this.baseline = saved.baseline
        this.dirty = this.seen.size > 0
      }
      for (const [id, at] of Object.entries(saved.seen ?? {})) {
        if (at !== undefined && at > (this.seen.get(id) ?? -1)) this.seen.set(id, at)
      }
    } catch {
      // With unavailable private storage, keep this connection in memory.
    }
    this.loaded = true
  }

  observe(rows: Session[], viewed: string) {
    if (!rows.length) return
    // SessionList sorts the complete host inventory by decreasing updatedAt.
    if (this.baseline === null) {
      this.baseline = rows[0].updatedAt
      this.dirty = true
    }
    const row = viewed && rows.find(row => row.sessionId === viewed)
    if (row && row.updatedAt > (this.seen.get(viewed) ?? -1)) {
      this.seen.set(viewed, row.updatedAt)
      this.dirty = true
    }
    if (!this.loaded || !this.scope || !this.dirty) return
    this.dirty = false
    const listed = new Set(rows.map(row => row.sessionId))
    for (const id of this.seen.keys()) if (!listed.has(id)) this.seen.delete(id)
    this.saving = this.saving.then(async () => {
      if (!this.scope) return
      try {
        // A queued import may have added unread markers since observe().
        await api.saveSessionSeen({ scope: this.scope, baseline: this.baseline, seen: Object.fromEntries(this.seen) })
      } catch {
        this.scope = ""
      }
    })
  }

  get importScope() {
    return this.loaded && this.baseline !== null ? this.scope : ""
  }

  showImport(changed: () => void) {
    const scope = this.importScope
    return showPreferenceImport({
      title: tr("恢复旧版未读标记"),
      name: "unread-import-preview",
      hint: tr(
        "选择旧版偏好文件（JSON 或 XML）。只恢复当前主机上被首次同步标为已读的对话。保留在这里查看过的记录和已有未读标记。本机记录不含设备标识，请核对文件来源。",
      ),
      success: tr("已恢复并核对未读标记。"),
      preview: async dialog => {
        await this.saving
        if (!dialog.open) return null
        if (scope !== this.scope) throw new Error("drawer/expired")
        return api.previewLegacyUnread(scope)
      },
      summary: preview => tr("可恢复 {0} 个对话的未读标记。", preview.unread),
      apply: id => {
        const result = this.saving.then(async () => {
          if (scope !== this.scope) throw new Error("drawer/expired")
          const marks = await api.applyLegacyUnread(scope, id)
          if (!marks) throw new Error("unread-import/unconfirmed")
          for (const [key, at] of Object.entries(marks)) {
            if (at !== undefined && !this.seen.has(key)) this.seen.set(key, at)
          }
          changed()
        })
        this.saving = result.catch(() => {})
        return result
      },
    })
  }

  unread(row: Session, current: string) {
    return (
      this.loaded &&
      this.baseline !== null &&
      !row.running &&
      row.sessionId !== current &&
      row.updatedAt > (this.seen.get(row.sessionId) ?? this.baseline)
    )
  }
}
