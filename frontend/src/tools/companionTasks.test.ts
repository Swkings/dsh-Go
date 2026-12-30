// @vitest-environment jsdom
import { afterEach, beforeAll, beforeEach, expect, it, vi } from "vitest"
import { companionTasks } from "./companionTasks"

const companion = vi.hoisted(() => vi.fn())
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({ Companion: companion }))
vi.mock("../api", () => ({ api: {} }))

const caps = { durableAcceptance: true, hostStoreId: "tasks", kinds: ["host.find_draft"], sourceRead: true }
const key = { taskId: "drafts", hostExecutionId: "run" }
const route = { connection: "generation", hostStoreId: "tasks" }
const summary = { ...key, state: "done", kind: "host.find_draft", taskRev: 4, updatedAtMs: 1000000 }
const report = {
  scope: { displayPath: "Notes", localDate: "2026-12-01", timeZone: "UTC" },
  matches: [{ relativePath: "A.md", sourceRef: "a", version: "original", modifiedAtMs: 500000, openable: true }],
  coverage: {
    entriesChecked: 3,
    matchingCandidates: 1,
    enumerationComplete: true,
    gaps: [{ reason: "unsupported" }],
  },
}
const step = { taskRev: summary.taskRev, stepKey: "readInputs", result: { completion: report } }
const done = { ...summary, steps: [step], artifacts: [] }
const source = {
  status: "available",
  taskRev: summary.taskRev,
  relativePath: "A.md",
  version: "original",
  content: "<img>原稿",
}
const requests = (op: string) => companion.mock.calls.filter(([name]) => name === op).map(([, args]) => args)
const control = (text: string) => [...document.querySelectorAll("button")].find(b => b.textContent === text)
const settle = () => vi.advanceTimersByTimeAsync(0)
async function click(text: string) {
  control(text)!.click()
  await settle()
}
async function show() {
  const dialog = companionTasks("generation")
  await settle()
  return dialog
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
beforeEach(() => {
  vi.useFakeTimers()
  companion.mockReset()
  companion.mockImplementation(async (op, args) => {
    if (op === "taskCapabilities") return caps
    if (op === "tasks") return args.cursor ? { tasks: [summary] } : { tasks: [], nextCursor: "next" }
    if (op === "taskFolder") return { folderRef: "folder", displayPath: "Desktop/Notes" }
    if (op === "task") return done
    throw new Error("unexpected " + op)
  })
})
afterEach(() => {
  vi.useRealTimers()
  document.body.replaceChildren()
})

it("uses a separate task store and the Host's canonical folder only after review", async () => {
  const dialog = await show()
  expect(requests("taskCapabilities")).toEqual([{ connection: "generation" }])
  expect(requests("tasks")).toEqual([route])
  await click("找草稿")
  expect(control("确认目录")!.disabled).toBe(true)
  const path = dialog.querySelector<HTMLInputElement>("input[type=text]")!
  expect(path.placeholder).toContain("绝对路径")
  path.value = "/home/demo/Notes"
  path.dispatchEvent(new Event("input"))
  dialog.querySelector<HTMLInputElement>("input[type=date]")!.value = "2026-12-01"
  await click("确认目录")
  expect(requests("taskFolder")).toEqual([{ ...route, path: "/home/demo/Notes" }])
  expect(dialog.textContent).toContain("Desktop/Notes")
  expect(requests("createTask")).toHaveLength(0)
  companion.mockRejectedValueOnce(new Error("companion/task-outcome-unknown"))
  await click("开始查找")
  const [sent] = requests("createTask")
  expect(sent).toMatchObject({
    ...route,
    kind: "host.find_draft",
    hostSessionId: null,
    afterExit: "continue",
    allowQueue: false,
    args: {
      scope: "currentLevel",
      dateBy: "modified",
      timeZone: Intl.DateTimeFormat().resolvedOptions().timeZone,
      extensions: ["md", "txt"],
      localDate: "2026-12-01",
      folderRef: "folder",
    },
  })
  expect(JSON.stringify(sent)).not.toContain("/home/demo/Notes")
  expect(dialog.textContent).toContain(sent.taskId)
  await click("刷新")
  expect(requests("createTask")).toHaveLength(1)
  expect(requests("task")).toEqual([
    { ...route, taskId: sent.taskId, kind: sent.kind, origin: sent.origin, hostSessionId: null },
  ])
})

it.each([
  ["matching", source, true],
  ["changed version", { ...source, version: "replacement" }, false],
  ["different path", { ...source, relativePath: "B.md" }, false],
  ["different revision", { ...source, taskRev: 3 }, false],
] as const)(
  "checks the original execution, revision, path and version before showing %s source",
  async (_, doc, available) => {
    const dialog = await show()
    await click("加载更多")
    expect(requests("tasks")[1]).toEqual({ ...route, cursor: "next" })
    await click("找草稿 · 已完成")
    expect(requests("task")).toEqual([{ ...route, ...key }])
    expect(dialog.textContent).toContain("结果可能不完整")
    expect(dialog.textContent).toContain("任务版本 4")
    companion.mockResolvedValueOnce(doc)
    await click("查看原文")
    expect(requests("taskSource")).toEqual([{ ...route, ...key, sourceRef: "a" }])
    expect(dialog.querySelector("img")).toBeNull()
    expect(dialog.textContent!.includes("<img>原稿")).toBe(available)
    if (!available) expect(dialog.textContent).toContain("文件已更改或不可读")
    await click("返回")
    expect(dialog.textContent).toContain("A.md")
  },
)

it("labels retained results while a revision is pending and opens the original step's source", async () => {
  const dialog = await show()
  await click("加载更多")
  companion.mockResolvedValueOnce({
    ...done,
    state: "waiting",
    steps: [
      { ...step, taskRev: 3 },
      { ...step, result: null },
    ],
  })
  await click("找草稿 · 已完成")
  expect(dialog.textContent).toContain("历史版本 3")
  expect(dialog.textContent).not.toContain("任务版本 4")
  companion.mockResolvedValueOnce({ ...source, taskRev: 3 })
  await click("查看原文")
  expect(dialog.textContent).toContain("<img>原稿")
})

it.each(["candidateLimitReached", "entryLimitReached"])(
  "does not imply an exhaustive search after %s",
  async flag => {
    const dialog = await show()
    await click("加载更多")
    const coverage = { ...report.coverage, entriesChecked: 200, matchingCandidates: 21, [flag]: true, gaps: [] }
    companion.mockResolvedValueOnce({
      ...done,
      steps: [{ ...step, result: { completion: { ...report, coverage } } }],
    })
    await click("找草稿 · 已完成")
    expect(dialog.textContent).toContain("匹配 21 项")
    expect(dialog.textContent).toContain("结果可能不完整")
  },
)

it.each([caps.kinds, [], ["host.notes_to_todo"]].map(kinds => ({ kinds })))(
  "can cancel the original execution when available creation types are $kinds",
  async ({ kinds }) => {
    companion.mockResolvedValueOnce({ ...caps, kinds })
    const dialog = await show()
    await click("加载更多")
    companion.mockResolvedValueOnce({ ...done, steps: [], state: "running" })
    await click("找草稿 · 已完成")
    await click("取消任务")
    expect(requests("cancelTask")).toHaveLength(0)
    companion.mockResolvedValueOnce({ ...done, state: "waiting", cancelRequested: true })
    await click("确认取消")
    expect(requests("cancelTask")).toEqual([
      { ...route, ...key, expectedTaskRev: 4, kind: summary.kind, operationId: expect.any(String) },
    ])
    expect(dialog.textContent).toContain("已请求取消")
    expect(control("取消任务")).toBeUndefined()
  },
)

it("does not offer unsupported work or bind a folder before the Host advertises it", async () => {
  companion.mockResolvedValueOnce({ ...caps, sourceRead: false })
  const dialog = await show()
  expect(control("找草稿")).toBeUndefined()
  dialog.close()
  companion.mockResolvedValueOnce({ ...caps, durableAcceptance: false })
  const blocked = await show()
  expect(blocked.textContent).toContain("直连")
  expect(requests("tasks")).toHaveLength(1)
  expect(requests("taskFolder")).toHaveLength(0)
})

it("gates creation on the host's advertised task and workbook formats", async () => {
  const kinds = ["host.notes_to_todo", "host.compare_drafts", "host.receipts_to_sheet"]
  companion.mockResolvedValueOnce({ ...caps, kinds, artifactRead: true })
  const dialog = await show()
  expect(control("整理待办")).toBeDefined()
  expect(control("对比草稿")).toBeDefined()
  expect(control("整理票据")).toBeUndefined()
  expect(control("找草稿")).toBeUndefined()
  companion.mockResolvedValueOnce({
    ...caps,
    kinds,
    artifactRead: true,
    receiptInputs: { formats: ["md", "txt"] },
  })
  await click("刷新")
  await click("整理票据")
  expect(dialog.textContent).toContain("md / txt")
  expect(dialog.textContent).not.toContain("PDF")
  expect(requests("createTask")).toHaveLength(0)
})

it("retires the request on navigation and ignores a late capability reply", async () => {
  let accept!: (v: unknown) => void
  const cancel = vi.fn()
  companion.mockReturnValueOnce(
    Object.assign(
      new Promise(resolve => {
        accept = resolve
      }),
      { cancel },
    ),
  )
  const dialog = companionTasks("generation")
  dialog.close()
  accept(caps)
  await settle()
  expect(cancel).toHaveBeenCalledOnce()
  expect(requests("tasks")).toHaveLength(0)
})
