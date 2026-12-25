// @vitest-environment jsdom
import { afterEach, beforeAll, beforeEach, expect, it, vi } from "vitest"
import { Timeline } from "./timeline"
import { requestText } from "./timelineActions"

const bridge = vi.hoisted(() => ({ TimelineEdit: vi.fn(), TimelineNotify: vi.fn() }))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => bridge)

const plan = { kind: "tree", tree: "plan" }
const target = { kind: "task", tree: "plan", task: "code" }
const report = { kind: "report", report: "week" }
const task = {
  id: "code",
  title: "写代码",
  parent: "group",
  status: "active",
  description: "先修正问题",
  done: [1, 2],
  priority: "P0",
  history: [{ at: 40000, status: "active", progress: 0.5, previousProgress: 0, note: "准备就绪" }],
}
const tree = {
  id: "plan",
  title: "下一步计划",
  tasks: [{ id: "group", title: "开发", status: "active", done: [0, 1] }, task],
}
const summary = { progress: ["修复完成", "已测试"], uncertainties: ["待验收"], userActions: ["请核对"] }
const view = {
  trees: [tree],
  activeTreeId: "plan",
  annotations: [],
  reports: [
    { id: "week", start: 10000, end: 50000, level: 1, summary, policy: "[10000,4]", children: ["day"] },
    { id: "day", level: 0, start: 30000, end: 50000, summary },
  ],
}
const note = { id: "saved-note", target, text: "补充测试", createdAt: 45000 }
const pause = {
  ...note,
  target: plan,
  text: requestText("pause"),
  control: { action: "pause", delivery: "sending" },
}
const control = { action: "control", dispatch: true, annotation: pause }
const result = { action: "annotate", annotation: note }

let timeline: Timeline
const sheet = () => document.querySelector<HTMLDialogElement>(".timeline-sheet")!
const popup = () => document.querySelector<HTMLDialogElement>(".timeline-editor")!
const b = (label: string, scope: ParentNode = popup() ?? sheet()) =>
  [...scope.querySelectorAll("button")].find(b => b.textContent === label)!
const click = (label: string) => b(label).click()
const settle = () => vi.advanceTimersByTimeAsync(0)
function open(data: unknown = view, editable = true) {
  timeline.update("session", "scope", data, editable)
  timeline.root.click()
}
function taskPage() {
  sheet().querySelector<HTMLButtonElement>(".timeline-task")!.click()
}
function type(text: string) {
  const input = popup().querySelector("textarea")!
  input.value = text
  input.dispatchEvent(new Event("input"))
  return input
}
function selected(file: File) {
  const input = popup().querySelector<HTMLInputElement>("input[type=file]")!
  Object.defineProperty(input, "files", { configurable: true, value: [file] })
  input.dispatchEvent(new Event("change"))
}
function pending() {
  let resolve!: (value: unknown) => void
  bridge.TimelineEdit.mockReturnValueOnce(new Promise(done => (resolve = done)))
  return resolve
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
  vi.resetAllMocks()
  timeline = new Timeline()
  const notice = document.createElement("div")
  notice.id = "notice"
  document.body.replaceChildren(timeline.root, notice)
  bridge.TimelineNotify.mockResolvedValue("accepted")
})
afterEach(() => {
  timeline.reset()
  document.body.replaceChildren()
  vi.useRealTimers()
})

it("hides absent projections, displays read-only progress, and follows live task details", () => {
  open(null)
  expect(timeline.root.hidden).toBe(true)
  expect(sheet()).toBeNull()
  open(view, false)
  expect(timeline.root.textContent).toContain("写代码")
  expect(timeline.root.textContent).toContain("50%")
  expect(b("导入任务树")).toBeUndefined()
  taskPage()
  expect(sheet().textContent).toContain("演进记录")
  expect(sheet().textContent).toContain("相关报告")
  expect(b("暂停")).toBeUndefined()
  timeline.update("session", "scope", { trees: [{ ...tree, tasks: [] }] }, false)
  expect(sheet().textContent).toContain("这一项已不在时间线里")
  expect(bridge.TimelineEdit).not.toHaveBeenCalled()
})

it("does not claim to have paused work when the host has just saved a request", async () => {
  open()
  click("暂停整个计划")
  expect(popup().textContent).toContain(requestText("pause"))
  expect(bridge.TimelineEdit).not.toHaveBeenCalled()
  const finish = pending()
  click("暂停")
  click("暂停")
  expect(bridge.TimelineEdit.mock.calls).toEqual([
    ["session", "scope", { action: "control", intent: "pause", target: plan, text: requestText("pause") }],
  ])
  finish(control)
  await settle()
  expect(bridge.TimelineNotify).toHaveBeenCalledOnce()
  const text = [
    "时间线 · 工作控制",
    "计划: 下一步计划 (plan)\n回复引用: saved-note",
    requestText("pause") + "\n记录任务状态的变化，再使用回复引用通过 timeline_reply 说明结果或阻碍。",
  ].join("\n\n")
  expect(bridge.TimelineNotify).toHaveBeenCalledWith("session", "scope", "saved-note", text)
  expect(sheet().textContent).toContain("已告诉 DSH")
  expect(sheet().textContent).not.toContain("已暂停")
  expect(b("暂停整个计划")).toBeTruthy()
  timeline.update(
    "session",
    "scope",
    {
      ...view,
      annotations: [{ ...pause, control: { ...pause.control, outcome: { status: "applied", at: 55000 } } }],
    },
    true,
  )
  expect(sheet().textContent).toContain("暂停 · 已处理")
})

it("skips control dispatch false and skips already answered annotations", async () => {
  open()
  click("暂停整个计划")
  bridge.TimelineEdit.mockResolvedValueOnce({ ...control, dispatch: false })
  click("暂停")
  await settle()
  taskPage()
  click("留言")
  type("补充测试")
  bridge.TimelineEdit.mockResolvedValueOnce({
    ...result,
    annotation: { ...note, reply: { text: "done", createdAt: 55000 } },
  })
  click("发送")
  await settle()
  expect(bridge.TimelineNotify).not.toHaveBeenCalled()
  expect(sheet().textContent).toContain("无需再次通知")
})

it("only offers resume for paused groups and honors a changed control status", () => {
  open({ ...view, trees: [{ ...tree, tasks: [{ ...task, parent: null, status: "paused" }] }] })
  click("继续整个计划")
  expect(popup().textContent).toContain(requestText("resume"))
  timeline.update("session", "scope", view, true)
  expect(b("继续").disabled).toBe(true)
  click("继续")
  expect(bridge.TimelineEdit).not.toHaveBeenCalled()
})

it("sends the admitted note and bounded current context once, with exact IDs", async () => {
  open()
  taskPage()
  click("留言")
  type("🐟".repeat(2001))
  expect(b("发送").disabled).toBe(true)
  type("token=private")
  expect(b("发送").disabled).toBe(true)
  type("  补充测试  ")
  const context = {
    treeTitle: "新计划",
    taskTitle: "修改",
    status: "blocked",
    note: "本".repeat(199) + "🐟abcd",
    description: "ignored",
  }
  bridge.TimelineEdit.mockResolvedValueOnce({ ...result, context })
  click("发送")
  await settle()
  expect(bridge.TimelineEdit).toHaveBeenCalledWith("session", "scope", {
    action: "annotate",
    target,
    text: "补充测试",
  })
  const expected = [
    "时间线 · 讨论",
    "任务: 修改 (code) · 受阻\n计划: 新计划 (plan)\n最近进展: " + "本".repeat(199) + "…\n回复引用: saved-note",
    "请在安全节点处理用户留言，使用回复引用通过 timeline_reply 保存结果，然后继续当前工作。",
    "用户留言:\n补充测试",
  ].join("\n\n")
  expect(bridge.TimelineNotify.mock.calls).toEqual([["session", "scope", "saved-note", expected]])
})

it("links a report to child summaries and notifies with its exact reporting window and action items", async () => {
  open()
  click("时间脉络")
  expect(b("周期报告 1")).toBeTruthy()
  sheet().querySelector<HTMLButtonElement>(".timeline-report")!.click()
  expect(sheet().textContent).toContain("下级汇总")
  expect(sheet().textContent).toContain("这段时间推进的任务")
  expect(b("暂停")).toBeUndefined()
  click("留言")
  type(note.text)
  bridge.TimelineEdit.mockResolvedValueOnce({
    ...result,
    annotation: { ...note, target: report },
    context: { start: "Mon", end: "Sun" },
  })
  click("发送")
  await settle()
  expect(bridge.TimelineNotify.mock.calls[0][3]).toContain(
    "报告: Mon – Sun (week)\n进度: 修复完成 已测试\n待定事项: 待验收\n你可以做的事: 请核对\n回复引用: saved-note",
  )
  click("返回")
  expect(b("周期报告 1")).toBeTruthy()
})

it.each(["unknown", "receiptFailed", "rejection"])(
  "never retries an uncertain delivery or receipt (%s)",
  async outcome => {
    open()
    bridge.TimelineEdit.mockResolvedValueOnce(control)
    if (outcome === "rejection") bridge.TimelineNotify.mockRejectedValueOnce(new Error("private"))
    else bridge.TimelineNotify.mockResolvedValueOnce(outcome)
    click("暂停整个计划")
    click("暂停")
    await settle()
    expect(sheet().textContent).toContain(
      outcome === "receiptFailed" ? "无法更新投递回执" : "无法确认 DSH 是否收到通知",
    )
    expect(sheet().textContent).not.toContain("private")
    timeline.update("session", "scope", view, true)
    expect(bridge.TimelineEdit).toHaveBeenCalledOnce()
    expect(bridge.TimelineNotify).toHaveBeenCalledOnce()
  },
)

it("does not notify a stale session or a mismatched annotation target", async () => {
  open()
  click("暂停整个计划")
  bridge.TimelineEdit.mockResolvedValueOnce({ ...control, annotation: { ...pause, target } })
  click("暂停")
  await settle()
  expect(bridge.TimelineNotify).not.toHaveBeenCalled()
  click("暂停整个计划")
  const finish = pending()
  click("暂停")
  timeline.update("session", "other", view, true)
  finish(control)
  await settle()
  expect(popup()).toBeNull()
  expect(sheet()).toBeNull()
  expect(bridge.TimelineNotify).not.toHaveBeenCalled()
})

it("priorities address only the selected task, clear with null, and send no prompt", async () => {
  open()
  taskPage()
  click("优先级")
  const select = popup().querySelector("select")!
  expect(select.value).toBe("P0")
  expect(b("保存").disabled).toBe(true)
  select.value = ""
  select.dispatchEvent(new Event("change"))
  bridge.TimelineEdit.mockResolvedValueOnce({ action: "priority" })
  click("保存")
  await settle()
  expect(bridge.TimelineEdit.mock.calls).toEqual([
    ["session", "scope", { action: "priority", tree: "plan", task: "code", priority: null }],
  ])
  expect(bridge.TimelineNotify).not.toHaveBeenCalled()
})

it("rejects large or malformed checkpoints locally and requires explicit review for copy and continue", async () => {
  open({})
  click("导入任务树")
  selected(new File(["x".repeat(2 * 1024 * 1024 + 1)], "bad.json"))
  await settle()
  expect(b("确认导入").disabled).toBe(true)
  selected(new File(["{}"], "bad.json"))
  await settle()
  expect(b("确认导入").disabled).toBe(true)
  const content = JSON.stringify({ format: "dsh-timeline-tree", version: 1, title: "导入计划", tasks: [] })
  selected(new File([content], "plan.timeline.json"))
  await settle()
  expect(popup().textContent).toContain("导入计划")
  for (const check of popup().querySelectorAll<HTMLInputElement>('input[type="checkbox"]')) {
    expect(check.checked).toBe(false)
    check.click()
  }
  expect(bridge.TimelineEdit).not.toHaveBeenCalled()
  timeline.setRunning(true)
  expect(b("确认导入").disabled).toBe(true)
  timeline.setRunning(false)
  bridge.TimelineEdit.mockResolvedValueOnce({ action: "import", tree: "loaded", reused: false, notified: false })
  click("确认导入")
  await settle()
  expect(bridge.TimelineEdit.mock.calls).toEqual([
    ["session", "scope", { action: "import", content, copy: true, continue: true }],
  ])
  expect(sheet().textContent).toContain("无法确认 DSH")
  expect(bridge.TimelineNotify).not.toHaveBeenCalled()
})

it("disables transfer while running and confirms deletion before making one owner request", async () => {
  timeline.setRunning(true)
  open()
  expect(b("导入任务树").disabled).toBe(true)
  expect(b("删除任务树").disabled).toBe(true)
  expect(sheet().textContent).toContain("当前回合结束")
  timeline.setRunning(false)
  click("删除任务树")
  expect(popup().textContent).toContain("会话和报告会保留")
  click("取消")
  expect(bridge.TimelineEdit).not.toHaveBeenCalled()
  click("删除任务树")
  bridge.TimelineEdit.mockResolvedValueOnce({ action: "remove", removed: true, notified: true })
  click("确认删除")
  await settle()
  expect(bridge.TimelineEdit.mock.calls).toEqual([["session", "scope", { action: "remove", tree: "plan" }]])
  expect(bridge.TimelineNotify).not.toHaveBeenCalled()
})

it("retains the draft for review when an edit may have succeeded without acknowledgement", async () => {
  open()
  click("留言")
  const draft = type("需要保留")
  bridge.TimelineEdit.mockRejectedValueOnce(new Error("token=fixture"))
  click("发送")
  await settle()
  expect(draft.value).toBe("需要保留")
  expect(popup().textContent).not.toContain("fixture")
  expect(popup().textContent).toContain("不要重复提交")
  click("发送")
  expect(bridge.TimelineEdit).toHaveBeenCalledOnce()
  expect(bridge.TimelineNotify).not.toHaveBeenCalled()
})

it("keeps the expanded range across a task drill-down and a live progress update", () => {
  const tasks = Array.from({ length: 55 }, (_, i) => ({
    id: "t" + i,
    title: "任务 " + i,
    status: "pending",
    done: [0, 2],
  }))
  const data = { trees: [{ ...tree, tasks }] }
  open(data)
  const rows = () => sheet().querySelectorAll<HTMLButtonElement>(".timeline-task")
  expect(rows()).toHaveLength(50)
  click("展开其余 5 项")
  rows()[54].click()
  expect(sheet().textContent).toContain("任务 54")
  click("返回")
  expect(rows()).toHaveLength(55)
  tasks[54].done = [1, 2]
  timeline.update("session", "scope", data, true)
  expect(rows()[54].textContent).toContain("50%")
})

it("permits a deliberate retry after a known local rejection, keeping the draft when no channel exists", async () => {
  open()
  click("留言")
  const draft = type("要继续编辑")
  bridge.TimelineEdit.mockRejectedValueOnce(new Error("timeline/busy"))
  click("发送")
  await settle()
  expect(b("发送").disabled).toBe(false)
  expect(popup().textContent).toContain("稍后重试")
  expect(bridge.TimelineEdit).toHaveBeenCalledOnce()
  bridge.TimelineEdit.mockResolvedValueOnce(null)
  click("发送")
  await settle()
  expect(draft.value).toBe("要继续编辑")
  expect(popup().textContent).toContain("当前连接不支持修改时间线")
  expect(b("发送").disabled).toBe(true)
  expect(bridge.TimelineNotify).not.toHaveBeenCalled()
})

it("reports a failed edit after the user dismisses its dialog", async () => {
  open()
  click("留言")
  type("需要核对")
  let reject!: (error: Error) => void
  bridge.TimelineEdit.mockReturnValueOnce(new Promise((_, fail) => (reject = fail)))
  click("发送")
  popup().close()
  reject(new Error("timeline/request-failed"))
  await settle()
  expect(sheet().textContent).toContain("不要重复提交")
  expect(bridge.TimelineNotify).not.toHaveBeenCalled()
})

it("preserves the running guard when the first timeline arrives after the session snapshot", () => {
  timeline.setRunning(true)
  timeline.update("session", "scope", null, false)
  open()
  expect(b("导入任务树").disabled).toBe(true)
})
