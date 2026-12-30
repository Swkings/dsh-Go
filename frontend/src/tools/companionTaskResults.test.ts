// @vitest-environment jsdom
import { afterEach, expect, it, vi } from "vitest"
import { taskResults, type Task } from "./companionTaskResults"

vi.mock("../api", () => ({ api: {} }))

const base: Task = {
  taskId: "task",
  hostExecutionId: "run",
  taskRev: 2,
  state: "done",
  updatedAtMs: 500,
  kind: "host.receipts_to_sheet",
  cancelRequested: false,
  steps: [],
  artifacts: [],
}
const file = {
  artifactId: "sheet",
  relativePath: "原件.xlsx",
  size: 200,
  sha256: "a".repeat(64),
  mediaType: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
}
const receipt = { ...base, artifacts: [{ ...file, taskRev: 1 }] }
const step = (stepKey: string, completion: unknown, taskRev = 2) => ({
  taskRev,
  stepKey,
  state: "done",
  result: { completion },
})
const request = vi.fn()
function show(task: Task, read = true) {
  const view = document.createElement("div")
  document.body.append(view)
  taskResults(
    task,
    view,
    async work => {
      try {
        await work()
      } catch {
        view.append("rejected")
      }
    },
    request,
    read,
  )
  return view
}
function button(label: string) {
  return [...document.querySelectorAll("button")].find(b => b.textContent === label)!
}
afterEach(() => {
  request.mockReset()
  document.body.replaceChildren()
})

it("shows the current model counts without usage, input, or a claim that a file was written", () => {
  const model = { sourceCount: 3, itemCount: 0, usage: { provider: "internal-provider" } }
  const view = show({
    ...base,
    kind: "host.notes_to_todo",
    state: "waiting",
    agreement: { args: { outputName: "本地.md", localDate: "2026-12-01", timeZone: "UTC" } },
    approval: { taskRev: 2 },
    steps: [
      step("readInputs", { gapCount: 1 }),
      step("model", { itemCount: 18, sourceCount: 11 }, 1),
      step("model", model),
    ],
  })
  expect(view.textContent).toContain("本地.md")
  expect(view.textContent).toContain("2026-12-01 · UTC")
  expect(view.textContent).toContain("3 份笔记中提取了 0 项待办")
  expect(view.textContent).toContain("结果可能不完整")
  expect(view.textContent).toContain("等待审批")
  expect(view.textContent).toContain("尚未确认文件已写入")
  expect(view.textContent).not.toMatch(/internal-provider|18 项/)
  expect(request).not.toHaveBeenCalled()
})

it("honors unknown status and ignores outdated approvals", () => {
  const model = { ...step("model", { sourceCount: 3, itemCount: 10 }), state: "unknown" }
  const view = show({
    ...base,
    kind: "host.notes_to_todo",
    approval: { taskRev: 1 },
    state: "unknown",
    steps: [model],
  })
  expect(view.textContent).toContain("模型提取结果未知")
  expect(view.textContent).not.toMatch(/等待审批|10 项/)
})

const part = { paragraphs: { from: 1, to: 2 }, excerpts: [{ text: "<i>原话</i>" }] }
const comparison = {
  published: true,
  sources: [
    { side: "a", displayName: "A.txt", readComplete: true, verifiedAtPublish: true },
    { side: "b", displayName: "B.md", readComplete: true, verifiedAtPublish: false },
  ],
  coverage: { comparisonComplete: true, totalChangeGroups: 2, gaps: [{ side: "b" }] },
  differences: [
    { id: "change", a: part, b: { boundary: { beforeParagraph: 2, afterParagraph: 3 }, excerpts: [] } },
  ],
  suggestions: {
    status: "available",
    items: [
      { differenceId: "change", practice: "建议文字" },
      { differenceId: "foreign", practice: "foreign" },
    ],
  },
}

it("keeps published evidence by revision separate from model advice", () => {
  const earlier = {
    ...comparison,
    published: false,
    selection: "source_order",
    suggestions: { status: "unavailable", items: [] },
  }
  const view = show({
    ...base,
    kind: "host.compare_drafts",
    steps: [
      step("report", earlier, 1),
      step("report", earlier),
      step("report", comparison),
      step("report", earlier),
    ],
  })
  const text = view.textContent!
  expect(text.match(/此报告尚未发布/g)).toHaveLength(1)
  expect(text).toContain("历史版本 1")
  expect(text).toContain("任务版本 2")
  expect(text).toContain("A · 旧稿 · A.txt")
  expect(text).toContain("发布时未能核实原件")
  expect(text).toContain("第 1–2 段")
  expect(text).toContain("第 2 段与第 3 段之间")
  expect(text).toContain("<i>原话</i>")
  expect(view.querySelector("i")).toBeNull()
  expect(text).toContain("没有可用的模型建议")
  expect(text).toContain("按原文顺序显示")
  expect(text.indexOf("建议文字")).toBeGreaterThan(text.indexOf("模型建议"))
  expect(text).not.toContain("foreign")
  expect(request).not.toHaveBeenCalled()
})

function receipts(name: string) {
  const sources = ["a", "b", "c", "d"].map(sourceRef => ({
    sourceRef,
    version: "version",
    displayName: name + sourceRef,
    readComplete: true,
    parseComplete: true,
    textLayerOnly: true,
  }))
  const rows = sources.map(({ sourceRef, version }) => ({
    sourceRef,
    version,
    date: { state: "unverified", value: "unverified-date" },
    item: { state: "unverified" },
    amount: {
      state: "verified",
      value: "CNY 1.00",
      evidence: { page: 1, lineStart: 2, lineEnd: 2, quote: sourceRef + " <img>" },
    },
  }))
  rows[2].version = "other"
  return {
    sources,
    rows,
    coverage: { inputCount: 4, rowsWithVerifiedFields: 2, gaps: [{ sourceRef: "b", field: "verification" }] },
  }
}

it("prefers workbook receipts and only displays evidence for the same verified input", () => {
  const view = show({
    ...base,
    steps: [
      step("readInputs", { report: receipts("older") }),
      step("writeSheet", { artifactId: "sheet", report: receipts("final") }),
      step("readInputs", { report: receipts("retry") }),
    ],
  })
  const text = view.textContent!
  expect(text).toContain("finala")
  expect(text).not.toMatch(/older|retry|unverified-date/)
  expect(text).toContain("4 份票据中有 2 份包含已核实字段")
  expect(text).toContain("第 1 页 · 第 2 行")
  expect(text).toContain("只检查了 PDF 文本层")
  expect(text).toContain("a <img>")
  expect(text).not.toMatch(/[bc] <img>/)
  expect(text.match(/CNY 1.00/g)).toHaveLength(2)
  expect(view.querySelector("img")).toBeNull()
  expect(button("导出 XLSX")).toBeUndefined()
})

it("requires artifact read capability and an actual workbook for this task", () => {
  show(receipt, false)
  show({ ...receipt, kind: "host.compare_drafts" })
  show({ ...base, artifacts: [{ ...file, taskRev: 2, mediaType: "text/plain" }] })
  expect(button("导出 XLSX")).toBeUndefined()
  expect(request).not.toHaveBeenCalled()
})

it.each(["saved", "cancelled", "failed"])(
  "reviews the selected historical workbook and trusts only a native saved receipt (%s)",
  async outcome => {
    const view = show(receipt)
    button("导出 XLSX").click()
    expect(view.textContent).toContain("历史版本 1")
    expect(view.textContent).toContain(file.relativePath)
    expect(view.textContent).toContain(file.sha256)
    button("取消").click()
    await Promise.resolve()
    expect(button("确认导出")).toBeUndefined()
    expect(request).not.toHaveBeenCalled()
    if (outcome === "failed") request.mockRejectedValueOnce(new Error("companion/task-artifact-changed"))
    else request.mockResolvedValueOnce({ saved: outcome === "saved" })
    button("导出 XLSX").click()
    button("确认导出").click()
    await vi.waitFor(() =>
      expect(button("确认导出") === undefined || view.textContent?.includes("rejected")).toBe(true),
    )
    expect(request.mock.calls).toEqual([
      ["exportTaskWorkbook", { taskId: "task", hostExecutionId: "run", artifact: file }],
    ])
    expect(view.textContent?.includes("工作簿已保存")).toBe(outcome === "saved")
  },
)

it("never exports from a stale confirmation", () => {
  const view = show(receipt)
  button("导出 XLSX").click()
  const confirm = button("确认导出")
  view.remove()
  confirm.click()
  expect(request).not.toHaveBeenCalled()
})
