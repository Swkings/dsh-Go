import { api, type ChatSetup } from "./api"
import { tr } from "./i18n"
import { maskSecrets } from "./privacy"
import { notify } from "./ui"

// Android may expose pasted image bytes as text. Keep only the typed prefix.
function storable(text: string) {
  if (text.includes("\0"))
    text = text
      .split(/[\ufffd\0]/, 1)[0]
      .replace(/[\x00-\x1f]+$/, "")
      .trimEnd()
  return maskSecrets(text) === text ? text : ""
}

export class DraftStore {
  private pending = new Map<string, { id: string; text: string; setup?: ChatSetup }>()
  private timer?: number
  private selected?: string
  private saved?: string
  // An empty scope is a temporary connection. Only a failed read can be retried.
  private scope?: string
  private closed = false
  private warned = false
  private saving = Promise.resolve()
  private loading: Promise<void>
  private resuming?: Promise<void>

  constructor(private readonly restore: (id: string, text: string, setup?: ChatSetup) => void) {
    this.loading = this.load()
  }

  get ready() {
    return this.loading
  }

  get startupSession() {
    return this.ready.then(() => (this.closed || this.selected !== undefined ? undefined : this.saved))
  }

  get loaded() {
    return this.scope !== undefined
  }

  private async load() {
    try {
      const page = await api.loadDrafts()
      if (this.closed) return
      this.scope = page.scope
      if (!this.scope) {
        this.pending.clear()
        this.selected = undefined
        return
      }
      this.saved = page.lastSessionId
      for (const { id, text, setup } of page.texts ?? []) {
        // A clear or deletion made while the keyring was locked also wins.
        if (this.pending.has(id)) continue
        if (setup) this.restore(id, text, setup)
        else this.restore(id, text)
      }
    } catch {
      this.warn()
    }
  }

  private warn(selection = false) {
    if (this.closed || this.warned) return
    this.warned = true
    notify(
      selection
        ? tr("系统安全存储不可用，请检查是否已解锁。")
        : tr("无法访问安全存储，草稿可能无法在重启后恢复。"),
    )
  }

  select(id: string) {
    if (this.closed || this.scope === "") return
    this.selected = id
    // Selecting the newly created chat can precede its first send. Keep the
    // draft timer so the outgoing prompt isn't briefly saved as unsent.
    void this.queueSelection()
  }

  private async queueSelection() {
    await this.ready
    this.saving = this.saving.then(async () => {
      const selected = this.selected
      if (this.closed || !this.scope || selected === undefined) return
      try {
        // An explicit empty choice also clears another Host's last selection.
        if (!selected || selected !== this.saved) await api.saveLastSession(this.scope, selected)
        this.saved = selected
        if (selected === this.selected) this.selected = undefined
      } catch {
        this.warn(true)
      }
    })
  }

  change(id: string, text: string, setup?: ChatSetup) {
    if (this.closed || this.scope === "") return
    this.pending.delete(id)
    this.pending.set(id, setup ? { id, text, setup } : { id, text })
    clearTimeout(this.timer)
    this.timer = window.setTimeout(() => void this.flush(), 400)
  }

  private async save() {
    if (this.closed || !this.scope || !this.pending.size) return
    const batch = [...this.pending.values()]
    try {
      await api.saveDrafts(
        this.scope,
        batch.map(edit => ({ ...edit, text: storable(edit.text) })),
      )
      // Keep newer edits, including a deletion made during this write. A
      // failed batch stays in edit order until the next explicit flush.
      for (const edit of batch) {
        if (this.pending.get(edit.id) === edit) this.pending.delete(edit.id)
      }
    } catch {
      this.warn()
    }
  }

  async flush() {
    clearTimeout(this.timer)
    if (this.selected !== undefined) await this.queueSelection()
    if (this.pending.size) {
      await this.ready
      if (this.closed || !this.scope) return
      this.saving = this.saving.then(() => this.save())
    }
    await this.saving
  }

  resume() {
    return (this.resuming ??= this.recover().finally(() => (this.resuming = undefined)))
  }

  private async recover() {
    await this.ready
    if (this.closed || this.scope === "") return
    if (this.scope === undefined) {
      this.loading = this.load()
      await this.ready
    }
    await this.flush()
  }

  close() {
    this.closed = true
    this.pending.clear()
    clearTimeout(this.timer)
  }
}
