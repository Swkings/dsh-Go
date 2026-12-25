import { ChevronRight, Copy, FileDiff } from "lucide"
import type { Message } from "./api"
import { tr } from "./i18n"
import { maskSecrets } from "./privacy"
import { button, el, icon, modal } from "./ui"
import "./fileChanges.css"

type Edit = NonNullable<Message["fileChange"]>
type FileRecord = { path: string; edits: Edit[]; added: number; removed: number }
type Changes = Map<string, FileRecord>

function add(files: Changes, edit: Edit) {
  const key = edit.path
    .trim()
    .replace(/^(?:\.\/)+/, "")
    .replace(/^\/root\/workspace\//, "")
  if (!key) return
  let file = files.get(key)
  if (!file) {
    // Keep distinct paths distinct even if their redacted labels coincide.
    const path = maskSecrets(key.replace(/[\r\n\t]/g, "�"))
    files.set(key, (file = { path, edits: [], added: 0, removed: 0 }))
  }
  file.edits.push(edit)
  for (const hunk of edit.hunks ?? []) {
    for (const line of hunk.lines ?? []) {
      if (line.startsWith("+")) file.added++
      if (line.startsWith("-")) file.removed++
    }
  }
}

function counts(files: Iterable<FileRecord>) {
  let added = 0
  let removed = 0
  for (const file of files) {
    added += file.added
    removed += file.removed
  }
  const stats = el("span", "change-counts")
  stats.append(el("span", "", "+" + added), el("span", "", "−" + removed))
  return stats
}

export class FileChanges {
  private session: Changes = new Map()
  private turn: Changes = new Map()
  private last?: HTMLElement
  private card?: HTMLButtonElement
  private review?: HTMLDialogElement
  private running = false
  private partial = false

  reset() {
    this.review?.close()
    this.review = undefined
    this.session.clear()
    this.turn = new Map()
    this.card = this.last = undefined
  }

  rebuild(root: HTMLElement, records: Message[], partial: boolean, running = this.running) {
    this.reset()
    this.partial = partial
    this.running = running
    for (const card of root.querySelectorAll(".change-card")) card.remove()
    if (!records.some(m => m.fileChange)) return
    const rows = new Map([...root.querySelectorAll<HTMLElement>(".message")].map(row => [row.dataset.seq, row]))
    for (const message of records) {
      const row = rows.get(String(message.seq))
      if (row && message.role !== "command") this.collect(message, row)
    }
    if (!running) this.show()
  }

  private collect(message: Message, row: HTMLElement) {
    if (message.role === "user") {
      this.show()
      this.turn = new Map()
      this.card = undefined
    }
    if (message.role === "tool" && !message.toolFailed && !message.toolStart && message.fileChange) {
      add(this.turn, message.fileChange)
      add(this.session, message.fileChange)
      this.card?.remove()
      this.card = undefined
    }
    this.last = row
  }

  append(message: Message, row: HTMLElement) {
    this.collect(message, row)
    if (!this.running) this.show()
  }

  setRunning(value: boolean) {
    this.running = value
    if (value) this.card?.remove()
    else this.show()
  }

  private show() {
    const turn = this.turn
    if (!turn.size || !this.last) return
    if (!this.card) {
      const card = button(tr("本轮改动"), FileDiff, "change-card")
      card.append(el("span", "", tr("{0} 个文件", turn.size)), counts(turn.values()), icon(ChevronRight))
      card.onclick = () => {
        if (!card.isConnected || !this.session.size) return
        const dialog = reviewFiles(turn, this.session, this.partial)
        this.review = dialog
        dialog.addEventListener("close", () => {
          if (this.review === dialog) this.review = undefined
        })
      }
      this.card = card
    }
    if (this.last.nextElementSibling !== this.card) this.last.after(this.card)
  }
}

// The patch follows the recorded edits, not a reconstruction of the working tree.
// Never infer line numbers for the viewer from the patch format's defaults.
function patch(file: FileRecord) {
  const body = [file.edits[0].created ? "--- /dev/null" : "--- a/" + file.path, "+++ b/" + file.path]
  const numbers = new Map<number, string>()
  const labels = new Map<number, string>()
  let unknown = false
  let hasLines = false
  for (const [editIndex, edit] of file.edits.entries()) {
    for (const hunk of edit.hunks ?? []) {
      const lines = hunk.lines ?? []
      if (!lines.length) continue
      hasLines = true
      const oldCount = lines.filter(line => !line.startsWith("+")).length
      const newCount = lines.filter(line => !line.startsWith("-")).length
      let oldLine = hunk.oldStart
      let newLine = hunk.newStart
      const missing = (oldCount && !oldLine) || (newCount && !newLine)
      const label = [file.edits.length > 1 && tr("第 {0} 次修改", editIndex + 1), missing && tr("行号未知")]
        .filter(Boolean)
        .join(" · ")
      if (label) labels.set(body.length, label)
      if (missing) unknown = true
      body.push(
        `@@ -${oldCount ? (oldLine ?? 1) : 0},${oldCount} +${newCount ? (newLine ?? 1) : 0},${newCount} @@`,
      )
      for (const line of lines) {
        const left = !line.startsWith("+") && oldLine != null ? String(oldLine++) : ""
        const right = !line.startsWith("-") && newLine != null ? String(newLine++) : ""
        numbers.set(body.length, left.padStart(5) + " " + right.padStart(5))
        body.push(line || " ")
      }
    }
  }
  // Treat the patch as a whole so multiline credentials are masked too.
  const raw = body.join("\n")
  const safe = maskSecrets(raw)
  const rows = safe.split("\n")
  const pre = el("pre", "change-patch")
  pre.tabIndex = 0
  if (!hasLines) pre.textContent = tr("空文件，没有可显示的改动")
  else if (rows.length !== body.length) pre.textContent = safe + "\n"
  else {
    for (const [index, text] of rows.entries()) {
      const gutter = numbers.get(index)
      const kind = !gutter ? "header" : text[0] === "+" ? "add" : text[0] === "-" ? "del" : "context"
      const line = el("span", kind, text + "\n")
      if (gutter) line.dataset.gutter = gutter
      if (labels.has(index)) line.dataset.label = labels.get(index)
      pre.append(line)
    }
  }
  return { pre, unknown, masked: safe !== raw || file.path.includes("••••••"), hasLines }
}

let wrap = true

function reviewFiles(turn: Changes, session: Changes, partial: boolean) {
  const dialog = modal(tr("改动文件"))
  dialog.className = "change-review"
  // Keep the reviewed text fixed while more results arrive in the background.
  const all = [...session].map(([key, f]) => ({ key, ...f, edits: [...f.edits] }))
  const current = [...turn].map(([key, f]) => ({ key, ...f, edits: [...f.edits] }))
  const tabs = el("div", "change-scopes")
  const here = button(tr("本轮改动"))
  const full = button(tr("对话改动"))
  const totals = el("span")
  tabs.append(here, full, totals)
  const picker = el("select")
  picker.setAttribute("aria-label", tr("改动文件"))
  const heading = el("div", "change-info")
  const editor = el("div", "change-view")
  const note = el("small")
  const actions = el("div", "actions")
  const label = el("label")
  const checkbox = el("input")
  checkbox.type = "checkbox"
  checkbox.checked = wrap
  checkbox.onchange = () => editor.classList.toggle("wrap", (wrap = checkbox.checked))
  editor.classList.toggle("wrap", wrap)
  label.append(checkbox, tr("自动换行"))
  const copy = button(tr("复制补丁"), Copy)
  const status = el("small")
  status.setAttribute("role", "status")
  actions.append(label, copy)
  let files = current

  function render() {
    const file = files[picker.selectedIndex]
    const lastTurn = file.edits.at(-1)?.turn
    const { pre, unknown, masked, hasLines } = patch(file)
    heading.replaceChildren(el("bdi", "", file.path), counts([file]))
    if (file.edits[0].created) heading.append(el("small", "", tr("新建文件")))
    if (files === all && lastTurn) heading.append(el("small", "", tr("最近修改 · 第 {0} 轮", lastTurn)))
    editor.replaceChildren(pre)
    status.textContent = ""
    note.textContent = [
      partial && tr("还有更早的消息未加载。"),
      tr("只统计已加载的记录里，用写入和编辑工具做的改动"),
      unknown && tr("未知行号按第 1 行写入补丁。"),
      masked && tr("已遮挡疑似敏感内容，复制的补丁也会保留遮挡。"),
      hasLines && tr("复制前请核对隐私和行号。多次修改按顺序列出，补丁可能无法直接应用。"),
    ]
      .filter(Boolean)
      .join(" · ")
    copy.disabled = !hasLines
    copy.onclick = async () => {
      if (!dialog.open || !pre.isConnected) return
      try {
        await navigator.clipboard.writeText(pre.textContent!)
        if (pre.isConnected) status.textContent = tr("已复制补丁")
      } catch {
        if (!pre.isConnected) return
        window.getSelection()?.selectAllChildren(pre)
        status.textContent = tr("无法访问剪贴板，请选中文本手动复制")
      }
    }
  }
  function select(scope: typeof current) {
    const key = files[picker.selectedIndex]?.key
    files = scope
    here.setAttribute("aria-pressed", String(files === current))
    full.setAttribute("aria-pressed", String(files === all))
    totals.replaceChildren(tr("{0} 个文件", files.length), counts(files))
    picker.replaceChildren(...files.map(file => new Option(file.path)))
    picker.selectedIndex = Math.max(
      0,
      files.findIndex(f => f.key === key),
    )
    render()
  }
  here.onclick = () => select(current)
  full.onclick = () => select(all)
  picker.onchange = render
  select(current)
  dialog.append(tabs, picker, heading, editor, note, status, actions)
  dialog.showModal()
  return dialog
}
