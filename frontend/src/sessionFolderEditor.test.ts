// @vitest-environment jsdom
import { afterEach, beforeAll, expect, it, vi } from "vitest"
import { applyLanguage, languages, tr } from "./i18n"
import { folderMark, showFolderEditor } from "./sessionFolderEditor"

const folders = [
  { id: "a", name: "Travel", emoji: "💼", tint: null, collapsed: false, sessionIds: ["hidden-session-id"] },
  { id: "b", name: "Design", emoji: "", tint: 0, collapsed: true, sessionIds: [] },
  { id: "c", name: "Ideas", emoji: "", tint: null, collapsed: false, sessionIds: [] },
]
const q = <T extends HTMLElement = HTMLButtonElement>(selector: string) => document.querySelector<T>(selector)!
const input = () => q<HTMLInputElement>("form input[type=text]")
const save = () => q("form button.primary")
const marks = () => [...document.querySelectorAll<HTMLInputElement>(".folder-marks input")]
const names = () => [...document.querySelectorAll(".folder-name")].map(b => b.textContent)
const change = vi.fn()
function enter(text: string) {
  input().value = text
  input().dispatchEvent(new Event("input"))
}
beforeAll(() => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
})
afterEach(() => {
  document.body.replaceChildren()
  change.mockClear()
})

it("creates a folder with one of the original marks, checks trimmed names and counts visible characters", () => {
  const dialog = showFolderEditor(folders, change)
  q(".folder-new").click()
  expect(document.activeElement).toBe(input())
  expect(save().disabled).toBe(true)
  expect(marks()).toHaveLength(18)
  expect(marks()[0].checked).toBe(true)
  enter("    ")
  expect(save().disabled).toBe(true)
  enter(" Travel ")
  expect(q("[role=alert]").textContent).toBe("已有同名文件夹")
  save().click()
  expect(change).not.toHaveBeenCalled()
  const full = "👩‍💻".repeat(20)
  enter(full + "a")
  expect(input().getAttribute("aria-invalid")).toBe("true")
  expect(save().disabled).toBe(true)
  enter(" " + full + " ")
  marks()[8].click()
  expect(marks()[8].getAttribute("aria-label")).toBe("颜色 8")
  marks()[13].click()
  expect(marks()[8].checked).toBe(false)
  const submit = save()
  submit.click()
  submit.click()
  expect(change).toHaveBeenCalledExactlyOnceWith({ kind: "create", name: full, emoji: "🛠️", tint: null })
  expect(dialog.open).toBe(false)
})

it("renames, recolors and clears an existing mark without mutating the supplied folders", () => {
  showFolderEditor(folders, change)
  q(".folder-name").click()
  expect(input().value).toBe("Travel")
  expect(
    marks()
      .find(mark => mark.checked)
      ?.getAttribute("aria-label"),
  ).toBe("💼")
  expect(save().disabled).toBe(false)
  enter("Design")
  expect(save().disabled).toBe(true)
  enter(" design ")
  marks()[1].click()
  save().click()
  expect(change).toHaveBeenCalledExactlyOnceWith({ kind: "edit", id: "a", name: "design", tint: 0, emoji: "" })
  expect(folders[0].emoji).toBe("💼")

  showFolderEditor(folders, change)
  q(".folder-row:nth-child(2) .folder-name").click()
  expect(marks()[1].checked).toBe(true)
  marks()[0].click()
  save().click()
  expect(change).toHaveBeenLastCalledWith({ kind: "edit", id: "b", name: "Design", tint: null, emoji: "" })
  expect(folderMark(folders[1]).dataset.tint).toBe("0")
  expect(folderMark(folders[2]).dataset.tint).toBeUndefined()
})

it("moves folders in both directions without losing the moved item or changing the input order", () => {
  const dialog = showFolderEditor(folders, change)
  const down = q(".folder-down")
  expect(q(".folder-up").disabled).toBe(true)
  expect(q(".folder-row:last-child .folder-down").disabled).toBe(true)
  down.click()
  expect(document.activeElement).toBe(down)
  expect(names()).toEqual(["Design", "💼Travel", "Ideas"])
  down.click()
  expect(down.disabled).toBe(true)
  expect(dialog.open).toBe(true)
  q(".folder-row:last-child .folder-up").click()
  expect(names()).toEqual(["Design", "💼Travel", "Ideas"])
  expect(change.mock.calls.map(([edit]) => edit)).toEqual([
    { kind: "move", id: "a", delta: 1 },
    { kind: "move", id: "a", delta: 1 },
    { kind: "move", id: "a", delta: -1 },
  ])
  expect(folders.map(f => f.id)).toEqual(["a", "b", "c"])
})

it("confirms deleting only the folder and ignores a canceled or closed confirmation", () => {
  const dialog = showFolderEditor(folders, change)
  const remove = q(".folder-delete")
  remove.click()
  const canceled = q(".actions button.danger")
  expect(dialog.textContent).toContain("只删除文件夹「Travel」，其中的对话会保留。")
  expect(dialog.outerHTML).not.toContain("hidden-session-id")
  const back = q(".actions button:not(.danger)")
  expect(document.activeElement).toBe(back)
  back.click()
  expect(document.activeElement).toBe(remove)
  remove.click()
  canceled.click()
  expect(change).not.toHaveBeenCalled()
  q(".actions button.danger").click()
  expect(change).toHaveBeenCalledExactlyOnceWith({ kind: "delete", id: "a" })
  expect(dialog.open).toBe(false)

  const next = showFolderEditor(folders, change)
  q(".folder-delete").click()
  const late = q(".actions button.danger")
  next.close()
  late.click()
  expect(change).toHaveBeenCalledOnce()
})

it("shows only destinations and accepts moving to another folder, moving out or creating with assignment", () => {
  const target = { title: "<img> Project", folderID: "a" }
  const dialog = showFolderEditor(folders, change, target)
  expect(dialog.querySelector("img,.folder-delete,.folder-up,.folder-down")).toBeNull()
  expect(q(".folder-target").textContent).toBe(target.title)
  expect(q(".folder-name[aria-current=true]").disabled).toBe(true)
  q(".folder-row:nth-child(2) .folder-name").click()
  expect(change).toHaveBeenCalledExactlyOnceWith({ kind: "assign", id: "b" })
  expect(dialog.open).toBe(false)
  showFolderEditor(folders, change, target)
  q(".folder-remove").click()
  expect(change).toHaveBeenLastCalledWith({ kind: "assign", id: "" })

  showFolderEditor([], change, { ...target, folderID: "" })
  expect(q(".folder-remove")).toBeNull()
  q(".folder-new").click()
  enter("Project")
  expect(save().textContent).toBe("新建并移入")
  save().click()
  expect(change).toHaveBeenCalledTimes(3)
  expect(change).toHaveBeenLastCalledWith({ kind: "create", name: "Project", emoji: "", tint: null })
})

it("localizes management, accessible actions and confirmation in every supported language", async () => {
  try {
    for (const code of Object.keys(languages)) {
      await applyLanguage(code)
      const dialog = showFolderEditor(folders, change)
      expect(dialog.getAttribute("aria-label")).toBe(tr("管理文件夹"))
      expect(q(".folder-up").getAttribute("aria-label")).toBe(tr("上移 {0}", "Travel"))
      q(".folder-delete").click()
      expect(dialog.textContent).toContain(tr("只删除文件夹「{0}」，其中的对话会保留。", "Travel"))
      dialog.close()
    }
    expect(change).not.toHaveBeenCalled()
  } finally {
    await applyLanguage("zh")
  }
})
