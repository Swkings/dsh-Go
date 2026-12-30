// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { taskForm } from "./companionTaskForm"

vi.mock("../api", () => ({ api: {} }))

const notes = "host.notes_to_todo"
const compare = "host.compare_drafts"
const receipts = "host.receipts_to_sheet"
const request = vi.fn()
const create = vi.fn()
const failed = vi.fn()
const dialog = document.createElement("dialog")
const button = (text: string) => [...dialog.querySelectorAll("button")].find(b => b.textContent === text)!
const ref = (n: number) => ({ sourceRef: "source-" + n, version: "version-" + n })

beforeEach(() => {
  vi.resetAllMocks()
  create.mockResolvedValue(undefined)
  document.body.append(dialog)
  dialog.open = true
  let folders = 0
  let inputs = 0
  request.mockImplementation(async (op, args) => {
    if (op === "taskFolder") return { folderRef: "folder-" + ++folders, displayPath: "/host" + args.path }
    if (op === "taskInput") return { ...ref(++inputs), displayName: args.name, size: 150 }
    throw new Error("unexpected operation")
  })
})
afterEach(() => {
  dialog.replaceChildren()
  dialog.remove()
})

function mount(kind: string, formats?: string[]) {
  const view = document.createElement("div")
  dialog.append(view)
  function back() {
    const b = document.createElement("button")
    b.textContent = "任务列表"
    b.onclick = () => view.replaceChildren()
    return b
  }
  taskForm(kind, view, back, work => work().catch(failed), request, create, formats)
}

function fill(...values: string[]) {
  const fields = dialog.querySelectorAll("input")
  expect(fields).toHaveLength(values.length)
  fields.forEach((field, index) => {
    field.value = values[index]
    field.dispatchEvent(new Event("input", { bubbles: true }))
  })
}

async function click(text: string) {
  const b = button(text)
  expect(b.disabled).toBe(false)
  b.click()
  await vi.dynamicImportSettled()
}

it("笔记按本地修改日期筛选，显示主机实际目录和模型范围，确认后只新建文件", async () => {
  mount(notes)
  fill("/notes", "2026-11-20", "/reports", "sub/todo.md")
  expect(button("核对目录和文件").disabled).toBe(true)
  fill("/notes", "2026-11-20", "/reports", "todo.md")
  expect(request).not.toHaveBeenCalled()
  await click("核对目录和文件")
  expect(request.mock.calls).toEqual([
    ["taskFolder", { path: "/notes" }],
    ["taskFolder", { path: "/reports" }],
  ])
  const timeZone = Intl.DateTimeFormat().resolvedOptions().timeZone
  for (const value of [
    "/host/notes",
    "2026-11-20",
    timeZone,
    "不含子目录",
    "完整正文交给模型",
    "/host/reports",
    "todo.md",
    "不覆盖",
    "离开后",
  ])
    expect(dialog.textContent).toContain(value)
  expect(create).not.toHaveBeenCalled()
  await click("确认创建")
  expect(create.mock.calls).toEqual([
    [
      notes,
      {
        folderRef: "folder-1",
        localDate: "2026-11-20",
        timeZone,
        dateBy: "modified",
        outputDirRef: "folder-2",
        outputName: "todo.md",
        writeMode: "createNew",
      },
    ],
  ])
})

it("同名草稿可来自两个目录，编辑后只提交重新核对的两个版本", async () => {
  mount(compare)
  fill("/first", "a.md", "/second", "../a.md")
  expect(button("核对目录和文件").disabled).toBe(true)
  fill("/first", "a.md", "/second", "a.md")
  await click("核对目录和文件")
  expect(request.mock.calls).toEqual([
    ["taskFolder", { path: "/first" }],
    ["taskInput", { folderRef: "folder-1", name: "a.md", kind: compare }],
    ["taskFolder", { path: "/second" }],
    ["taskInput", { folderRef: "folder-2", name: "a.md", kind: compare }],
  ])
  expect(dialog.textContent).toContain("/host/first\na.md")
  expect(dialog.textContent).toContain("/host/second\na.md")
  expect(dialog.textContent).toContain("模型")
  expect(dialog.textContent).toContain("不修改原件")
  expect(dialog.textContent).not.toContain("source-")
  await click("编辑")
  fill("/first", "a.md", "/second", "b.txt")
  await click("核对目录和文件")
  expect(dialog.textContent).toContain("/host/second\nb.txt")
  expect(create).not.toHaveBeenCalled()
  await click("确认创建")
  expect(create.mock.calls).toEqual([[compare, { a: ref(3), b: ref(4), maxHighlights: 3 }]])
})

it("四份票据按主机支持的格式、原顺序绑定，仅在确认后新建 XLSX", async () => {
  mount(receipts, ["txt", "pdf"])
  expect(dialog.textContent).toContain("PDF 最多 5 页")
  const values = ["/in", "one.txt", "/in", "two.PDF", "/in", "three.txt", "/in", "four.txt", "/out"]
  fill(...values, "sheet.csv")
  expect(button("核对目录和文件").disabled).toBe(true)
  fill(...values, "sheet.xlsx")
  await click("核对目录和文件")
  const names = ["one.txt", "two.PDF", "three.txt", "four.txt"]
  expect(request.mock.calls).toEqual([
    ["taskFolder", { path: "/in" }],
    ...names.map(name => ["taskInput", { folderRef: "folder-1", name, kind: receipts }]),
    ["taskFolder", { path: "/out" }],
  ])
  for (const value of [...names, "不调用模型", "/host/out", "sheet.xlsx", "不覆盖"])
    expect(dialog.textContent).toContain(value)
  expect(create).not.toHaveBeenCalled()
  await click("确认创建")
  expect(create.mock.calls).toEqual([
    [
      receipts,
      {
        inputs: [ref(1), ref(2), ref(3), ref(4)],
        outputDirRef: "folder-2",
        outputName: "sheet.xlsx",
        writeMode: "createNew",
      },
    ],
  ])
})

it("重复票据或主机未声明的格式不进入核对，返回列表不提交", async () => {
  mount(receipts, ["txt"])
  for (const name of ["a.txt", "d.pdf", "d.md", "..\\d.txt"]) {
    fill("/in", "a.txt", "/in", "b.txt", "/in", "c.txt", "/in", name, "/out", "bill.xlsx")
    expect(button("核对目录和文件").disabled).toBe(true)
  }
  expect(request).not.toHaveBeenCalled()
  fill("/in", "a.txt", "/in", "b.txt", "/in", "c.txt", "/in", "d.txt", "/out", "bill.xlsx")
  await click("核对目录和文件")
  await click("任务列表")
  expect(create).not.toHaveBeenCalled()
})

it("绑定被拒绝时交还原有错误处理，不继续绑定也不提交", async () => {
  mount(compare)
  const error = new Error("companion/task-input-changed")
  request.mockResolvedValueOnce({ folderRef: "folder", displayPath: "/host/old" }).mockRejectedValueOnce(error)
  fill("/old", "a.md", "/new", "b.md")
  await click("核对目录和文件")
  expect(failed).toHaveBeenCalledWith(error)
  expect(request).toHaveBeenCalledTimes(2)
  expect(button("确认创建")).toBeUndefined()
  expect(create).not.toHaveBeenCalled()
})

it("目录回执迟于关闭时不继续访问文件", async () => {
  mount(compare)
  let finish!: (folder: object) => void
  request.mockReturnValueOnce(new Promise(resolve => (finish = resolve)))
  fill("/old", "a.md", "/new", "b.md")
  await click("核对目录和文件")
  dialog.open = false
  finish({ folderRef: "folder", displayPath: "/host/old" })
  await vi.dynamicImportSettled()
  expect(request).toHaveBeenCalledTimes(1)
  expect(create).not.toHaveBeenCalled()
})
