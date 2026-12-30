import { tr } from "./i18n"
import { folderMark } from "./sessionFolderEditor"
import type { SessionFolders } from "./sessionFolders"
import { el } from "./ui"

// The next chat's destination is a one-shot local choice. It is neither
// a host workspace nor part of the saved text or agent setup.
export class NewChatFolder {
  readonly root = el("label", "new-chat-folder")
  private picker = el("select")
  private mark = folderMark({ tint: null, emoji: "" })
  private owner?: SessionFolders
  target?: { owner: SessionFolders; id: string }

  constructor() {
    this.root.append(this.mark, this.picker)
    this.root.hidden = true
    this.picker.onchange = () => this.choose(this.picker.value)
  }

  bind(state?: SessionFolders) {
    this.owner = state
    const folders = state?.ready ? state.folders : []
    this.root.hidden = !folders.length
    this.picker.setAttribute("aria-label", tr("新对话的文件夹"))
    this.picker.replaceChildren(
      new Option(tr("不放入文件夹"), ""),
      ...folders.map(folder => new Option(folder.name, folder.id)),
    )
    const saved = this.target
    if (saved && (saved.owner !== state || !folders.some(folder => folder.id === saved.id)))
      this.target = undefined
    this.render()
  }

  choose(id: string) {
    if (!id && !this.target) return
    this.target = id && this.owner ? { owner: this.owner, id } : undefined
    this.render()
  }

  private render() {
    const folder = this.owner?.folders.find(folder => folder.id === this.target?.id)
    this.picker.value = folder?.id ?? ""
    this.picker.title = folder?.name || tr("新对话的文件夹")
    const mark = folderMark(folder ?? { tint: null, emoji: "" })
    this.mark.replaceWith(mark)
    this.mark = mark
  }
}
