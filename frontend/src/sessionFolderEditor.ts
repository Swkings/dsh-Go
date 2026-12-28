import { ArrowDown, ArrowUp, Check, Folder, FolderMinus, FolderPlus, Pencil, Trash2 } from "lucide"
import type { SessionFolder } from "../bindings/github.com/Swkings/dsh-Go/internal/desktop/models"
import { locale, tr } from "./i18n"
import { maskSecrets } from "./privacy"
import { button, el, icon, iconButton, modal } from "./ui"
import "./sessionFolderEditor.css"

type Mark = Pick<SessionFolder, "tint" | "emoji">
export type FolderEdit =
  | ({ kind: "create"; name: string } & Mark)
  | ({ kind: "edit"; id: string; name: string } & Mark)
  | { kind: "delete"; id: string }
  | { kind: "move"; id: string; delta: -1 | 1 }
  | { kind: "assign"; id: string }

export function folderMark({ tint, emoji }: Mark) {
  const mark = el("span", "session-folder-mark", emoji)
  mark.setAttribute("aria-hidden", "true")
  if (!emoji) {
    if (tint != null) mark.dataset.tint = String(tint)
    mark.append(icon(Folder))
  }
  return mark
}

function markPicker(initial?: Mark) {
  const field = el("fieldset", "folder-marks")
  field.append(el("legend", "", tr("标记")))
  let selected: Mark = { tint: initial?.emoji ? null : (initial?.tint ?? null), emoji: initial?.emoji ?? "" }
  function option(label: string, tint: number | null, emoji = "") {
    const key = el("label")
    key.title = label
    const radio = el("input")
    radio.type = "radio"
    radio.name = "folderMark"
    radio.setAttribute("aria-label", label)
    radio.checked = tint === selected.tint && emoji === selected.emoji
    const mark = { tint, emoji }
    radio.onchange = () => {
      selected = mark
    }
    key.append(radio, folderMark(mark))
    field.append(key)
  }
  option(tr("默认"), null)
  for (let i = 0; i < 8; i++) option(tr("颜色 {0}", i + 1), i)
  const choices = ["📁", "💼", "🧪", "📚", "🛠️", "💡", "🎯", "⭐", "🎨"]
  if (selected.emoji && !choices.includes(selected.emoji)) choices.push(selected.emoji)
  for (const emoji of choices) option(emoji, null, emoji)
  return { field, value: () => selected }
}

export function showFolderEditor(
  folders: readonly SessionFolder[],
  change: (operation: FolderEdit) => void,
  target?: { title: string; folderID: string; anyFiled?: boolean },
  preferences?: HTMLElement,
) {
  const heading = target ? tr("移到文件夹") : tr("管理文件夹")
  const dialog = modal(heading)
  dialog.classList.add("session-folder-editor")
  if (target) dialog.append(el("p", "folder-target", maskSecrets(target.title)))
  const home = el("div", "folder-home")
  const list = el("div", "folder-list")
  const add = button(tr("新建文件夹"), FolderPlus, "folder-new")
  if (preferences) home.append(preferences)
  home.append(add, list)
  dialog.append(home)

  function active(origin: HTMLElement) {
    return dialog.open && origin.isConnected && dialog.contains(origin)
  }

  function finish(origin: HTMLElement, operation: FolderEdit) {
    if (!active(origin)) return
    change(operation)
    dialog.close()
  }

  function page(title: string, origin: HTMLElement, content: HTMLElement, action: HTMLButtonElement) {
    const back = button(tr("取消"))
    const actions = el("div", "actions")
    actions.append(back, action)
    content.append(actions)
    const titleBar = dialog.querySelector("h2")!
    titleBar.textContent = title
    dialog.setAttribute("aria-label", title)
    home.replaceWith(content)
    back.onclick = () => {
      content.replaceWith(home)
      titleBar.textContent = heading
      dialog.setAttribute("aria-label", heading)
      origin.focus()
    }
    return back
  }

  function edit(origin: HTMLElement, initial?: SessionFolder) {
    const form = el("form")
    const name = el("input")
    name.type = "text"
    name.autocomplete = "off"
    name.value = initial?.name ?? ""
    name.setAttribute("aria-label", tr("文件夹名称"))
    name.placeholder = tr("文件夹名称")
    const marks = markPicker(initial)
    const problem = el("div", "problem")
    problem.setAttribute("role", "alert")
    const submit = button(
      initial ? tr("保存") : target ? tr("新建并移入") : tr("新建文件夹"),
      undefined,
      "primary",
    )
    submit.type = "submit"
    form.append(name, problem, marks.field)
    page(initial ? tr("编辑文件夹") : tr("新建文件夹"), origin, form, submit)

    const segmenter = typeof Intl.Segmenter === "function" ? new Intl.Segmenter(locale()) : null
    function validate() {
      const value = maskSecrets(name.value.trim())
      let length = 0
      for (const _ of segmenter?.segment(value) ?? value) {
        if (++length > 20) break
      }
      const duplicate = value !== initial?.name && folders.some(folder => folder.name === value)
      problem.textContent = length > 20 ? tr("文件夹名称最多 20 个字符。") : duplicate ? tr("已有同名文件夹") : ""
      name.setAttribute("aria-invalid", String(!!problem.textContent))
      submit.disabled = !value || !!problem.textContent
      return value
    }
    name.oninput = validate
    form.onsubmit = event => {
      event.preventDefault()
      const value = validate()
      if (submit.disabled) return
      const draft = { name: value, ...marks.value() }
      finish(form, initial ? { kind: "edit", id: initial.id, ...draft } : { kind: "create", ...draft })
    }
    validate()
    name.focus()
    name.select()
  }

  function confirmDelete(origin: HTMLElement, folder: SessionFolder) {
    const panel = el("div")
    panel.append(el("p", "", tr("只删除文件夹「{0}」，其中的对话会保留。", folder.name)))
    const remove = button(tr("确认删除"), undefined, "danger")
    remove.onclick = () => finish(remove, { kind: "delete", id: folder.id })
    page(tr("删除文件夹"), origin, panel, remove).focus()
  }

  function boundaries() {
    for (const item of list.children) {
      item.querySelector<HTMLButtonElement>(".folder-up")!.disabled = !item.previousElementSibling
      item.querySelector<HTMLButtonElement>(".folder-down")!.disabled = !item.nextElementSibling
    }
  }

  add.onclick = () => edit(add)
  for (const folder of folders) {
    const row = el("div", "folder-row")
    const choose = button(folder.name, undefined, "folder-name")
    choose.prepend(folderMark(folder))
    row.append(choose)
    list.append(row)
    if (target) {
      if (folder.id === target.folderID) {
        choose.disabled = true
        choose.setAttribute("aria-current", "true")
        choose.append(icon(Check))
      }
      choose.onclick = () => finish(choose, { kind: "assign", id: folder.id })
      continue
    }

    choose.append(icon(Pencil, 15))
    choose.setAttribute("aria-label", tr("编辑文件夹「{0}」", folder.name))
    choose.onclick = () => edit(choose, folder)
    const up = iconButton(tr("上移 {0}", folder.name), ArrowUp)
    const down = iconButton(tr("下移 {0}", folder.name), ArrowDown)
    const remove = iconButton(tr("删除文件夹「{0}」", folder.name), Trash2)
    up.classList.add("folder-up")
    down.classList.add("folder-down")
    remove.classList.add("folder-delete", "danger")
    row.append(up, down, remove)
    remove.onclick = () => confirmDelete(remove, folder)
    function move(delta: -1 | 1) {
      const sibling = delta < 0 ? row.previousElementSibling : row.nextElementSibling
      if (!sibling || !active(row)) return
      change({ kind: "move", id: folder.id, delta })
      if (delta < 0) sibling.before(row)
      else sibling.after(row)
      boundaries()
      const moved = delta < 0 ? up : down
      if (moved.disabled) choose.focus()
      else moved.focus()
    }
    up.onclick = () => move(-1)
    down.onclick = () => move(1)
  }
  if (!target) boundaries()
  if (target?.folderID || target?.anyFiled) {
    const remove = button(tr("移出文件夹"), FolderMinus, "folder-remove")
    remove.onclick = () => finish(remove, { kind: "assign", id: "" })
    home.append(remove)
  }
  dialog.showModal()
  return dialog
}
