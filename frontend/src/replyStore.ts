import { api } from "./api"
import { tr } from "./i18n"
import { ReplyIndex } from "./replyIndex"
import { errorText, notify } from "./ui"

export class ReplyStore {
  private connection = ""
  private revision = 0
  private warned = false
  index = new ReplyIndex()

  constructor(private changed: (index: ReplyIndex) => void) {
    api.onReplyVersions(connection => {
      if (connection === this.connection) void this.load()
    })
  }

  reset(connected: boolean) {
    this.connection = ""
    this.revision++
    this.warned = false
    this.index = new ReplyIndex()
    this.changed(this.index)
    if (connected) void this.load()
  }

  private async load() {
    const revision = ++this.revision
    try {
      if (!this.connection) {
        const connection = await api.promptConnection()
        if (revision !== this.revision) return
        this.connection = connection
      }
      const data = await api.replyVersions(this.connection)
      if (revision !== this.revision) return
      this.index = new ReplyIndex(data)
      this.changed(this.index)
      if (data.unsaved && !this.warned) notify(tr("回答版本关系未保存，重启后可能无法切换。"))
      this.warned = !!data.unsaved
    } catch (e) {
      if (revision === this.revision) notify(errorText(e))
    }
  }
}
