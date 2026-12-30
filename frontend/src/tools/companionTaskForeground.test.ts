// @vitest-environment jsdom
import { afterEach, beforeAll, beforeEach, expect, it, vi } from "vitest"
import { companionTasks } from "./companionTasks"

const call = vi.hoisted(() => vi.fn())
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({ Companion: call }))
vi.mock("../api", () => ({ api: {} }))

const kind = "host.notes_to_todo"
const route = { connection: "current", hostStoreId: "separate-store" }
const caps = { hostStoreId: route.hostStoreId, kinds: [kind], durableAcceptance: true, notesForeground: true }
const ids = { taskId: "saved", hostExecutionId: "original" }
const origin = { sourceSessionId: "local-selection", messageId: "message", itemNo: 0 }
const foregroundFolders = { input: "/host/notes", output: "/host/reports" }
const approval = {
  taskRev: 1,
  agentId: "agent",
  stepKey: "writePage",
  eventId: "wire",
  approvalId: "audit",
  callId: null,
}
const task = {
  ...ids,
  kind,
  origin,
  taskRev: 1,
  state: "waiting",
  cancelRequested: false,
  updatedAtMs: 100,
  artifacts: [],
  steps: [],
  agreement: { afterExit: "pause", args: { outputName: "todo.md", localDate: "2026-12-01", timeZone: "UTC" } },
  canRunForeground: true,
  foregroundFolders,
  waitReason: "foreground_required",
}
const approvalEvent = {
  event: { type: "approval", sessionId: "agent", toolName: "companion.notes.writePage", eventId: "occurrence" },
}
const target = { ...route, ...ids, kind, expectedTaskRev: 1 }
const requests = (op: string) => call.mock.calls.filter(([name]) => name === op).map(([, args]) => args)
const control = (text: string) => [...document.querySelectorAll("button")].find(b => b.textContent === text)
const settle = () => vi.advanceTimersByTimeAsync(0)
async function click(text: string) {
  const b = control(text)!
  expect(b.disabled).toBe(false)
  b.click()
  await settle()
}
function delayed() {
  let resolve!: (data: object) => void
  let reject!: (problem: Error) => void
  const pending = new Promise<object>((ok, no) => {
    resolve = ok
    reject = no
  })
  const cancel = vi.fn(() => reject(new Error("cancelled")))
  return { pending: Object.assign(pending, { cancel }), resolve, reject, cancel }
}
let stream: ReturnType<typeof delayed>
let snapshot: object
let dialog: HTMLDialogElement
async function open() {
  dialog = companionTasks(route.connection)
  await settle()
}
async function runNotes() {
  await open()
  await click("整理待办 · 等待中")
  await click("前台运行")
  expect(requests("runTaskForeground")).toHaveLength(0)
  for (const text of [
    foregroundFolders.input,
    foregroundFolders.output,
    "todo.md",
    "2026-12-01",
    "完整正文交给模型",
    "可能产生费用",
  ])
    expect(dialog.textContent).toContain(text)
  const confirm = control("确认前台运行")!
  await click("确认前台运行")
  confirm.click()
  await settle()
  expect(requests("runTaskForeground")).toEqual([{ ...target, origin, foregroundId: expect.any(String) }])
  expect(control("前台运行")).toBeUndefined()
  expect(control("停止前台运行")).toBeDefined()
}
async function approve() {
  snapshot = { ...task, waitReason: "approval", approval }
  await click("刷新")
  await click("查看审批")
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
  stream = delayed()
  snapshot = task
  call.mockReset().mockImplementation((op: string, args) => {
    switch (op) {
      case "taskCapabilities":
        return Promise.resolve(caps)
      case "tasks":
        return Promise.resolve({ tasks: [task] })
      case "taskFolder":
        return Promise.resolve({ folderRef: "id-" + args.path.slice(1), displayPath: "/host" + args.path })
      case "createTask":
      case "task":
        return Promise.resolve(snapshot)
      case "runTaskForeground":
        return stream.pending
      case "stopTaskForeground":
        return Promise.resolve({ stopped: true })
      case "taskApproval":
        return Promise.resolve(approvalEvent)
      case "respondTaskApproval":
        return Promise.resolve({ submitted: true })
      case "cancelTask":
        return Promise.resolve({ ...task, cancelRequested: true, state: "cancelled" })
      default:
        throw new Error("unexpected operation " + op)
    }
  })
})
afterEach(async () => {
  if (dialog?.open) dialog.close()
  await settle()
  vi.restoreAllMocks()
  vi.useRealTimers()
  document.body.replaceChildren()
})

it.each([false, true])(
  "creates a foreground agreement only after opt-in (%s) without starting it",
  async pause => {
    await open()
    await click("整理待办")
    const fields = dialog.querySelectorAll<HTMLInputElement>("input[type=text]")
    fields.forEach((input, i) => {
      input.value = ["/notes", "/reports", "todo.md"][i]
      input.dispatchEvent(new Event("input"))
    })
    const checkbox = dialog.querySelector<HTMLInputElement>("input[type=checkbox]")!
    expect(checkbox.checked).toBe(false)
    if (pause) checkbox.click()
    await click("核对目录和文件")
    expect(dialog.textContent).toContain(pause ? "创建后等待" : "离开后任务继续执行")
    expect(requests("createTask")).toHaveLength(0)
    call.mockRejectedValueOnce(new Error("companion/task-outcome-unknown"))
    await click("确认创建")
    const [created] = requests("createTask")
    expect(created.afterExit).toBe(pause ? "pause" : "continue")
    expect(created.foregroundFolders).toEqual(pause ? foregroundFolders : undefined)
    expect(created.origin.sourceSessionId).toBe("companion")
    await click("刷新")
    expect(requests("task")).toEqual([
      {
        ...route,
        taskId: created.taskId,
        origin: created.origin,
        kind,
        hostSessionId: null,
        ...(pause && { afterExit: "pause" }),
      },
    ])
    expect(requests("createTask")).toHaveLength(1)
    expect(requests("runTaskForeground")).toHaveLength(0)
  },
)

it("does not offer pause or resume without Host support", async () => {
  call.mockResolvedValueOnce({ ...caps, notesForeground: false })
  await open()
  await click("整理待办")
  expect(dialog.querySelector("input[type=checkbox]")).toBeNull()
  await click("任务列表")
  await click("整理待办 · 等待中")
  expect(control("前台运行")).toBeUndefined()
})

it.each([
  { canRunForeground: false },
  { foregroundFolders: undefined },
  { cancelRequested: true },
  { kind: "host.receipts_to_sheet" },
  { state: "done" },
  { agreement: { afterExit: "continue", args: {} } },
])("never starts from an ineligible receipt %o", async fields => {
  snapshot = { ...task, ...fields }
  await open()
  await click("整理待办 · 等待中")
  expect(control("前台运行")).toBeUndefined()
})

it("keeps cancellation available when secure storage cannot validate local ownership", async () => {
  snapshot = { ...task, foregroundStorageError: true }
  await open()
  await click("整理待办 · 等待中")
  expect(control("前台运行")).toBeUndefined()
  expect(dialog.textContent).toContain("系统安全存储不可用")
  await click("取消任务")
  await click("确认取消")
  expect(requests("cancelTask")).toEqual([{ ...target, operationId: expect.any(String) }])
  expect(requests("runTaskForeground")).toHaveLength(0)
})

it("keeps refresh and approval usable during the run, then rereads after completion", async () => {
  await runNotes()
  const { foregroundId } = requests("runTaskForeground")[0]
  await approve()
  await click("仅允许这一次")
  expect(requests("taskApproval")).toEqual([{ ...target, approval, foregroundId }])
  expect(requests("respondTaskApproval")).toEqual([
    { ...target, approval, foregroundId, occurrence: "occurrence", decision: "allowed-once" },
  ])
  snapshot = { ...task, state: "done" }
  stream.resolve(task)
  await settle()
  expect(requests("task")).toHaveLength(3)
  expect(dialog.textContent).toContain("整理待办 · 已完成")
  expect(control("停止前台运行")).toBeUndefined()
  expect(requests("stopTaskForeground")).toHaveLength(0)
})

it("withdraws only the running grant, rejects a stale approval and requires a fresh confirmation", async () => {
  await runNotes()
  await approve()
  const stale = control("仅允许这一次")!
  await click("停止前台运行")
  stale.click()
  await settle()
  expect(requests("respondTaskApproval")).toHaveLength(0)
  expect(requests("stopTaskForeground")).toEqual(requests("runTaskForeground"))
  expect(stream.cancel).toHaveBeenCalledOnce()
  expect(requests("cancelTask")).toHaveLength(0)
  expect(requests("task")).toHaveLength(3)
  expect(control("查看审批")).toBeUndefined()
  stream = delayed()
  await click("前台运行")
  await click("确认前台运行")
  expect(control("查看审批")).toBeUndefined()
  const runs = requests("runTaskForeground")
  expect(runs).toHaveLength(2)
  expect(runs[1].foregroundId).not.toBe(runs[0].foregroundId)
})

it.each(["hidden", "pagehide", "freeze", "close", "removed", "dialog hidden", "list", "cancel"])(
  "withdraws on %s without retry or durable cancellation",
  async path => {
    await runNotes()
    await approve()
    const stale = control("拒绝")!
    if (path === "hidden") {
      const hidden = vi.spyOn(document, "hidden", "get").mockReturnValue(true)
      document.dispatchEvent(new Event("visibilitychange"))
      hidden.mockReturnValue(false)
      document.dispatchEvent(new Event("visibilitychange"))
    } else if (path === "close") dialog.close()
    else if (path === "removed") dialog.remove()
    else if (path === "dialog hidden") dialog.hidden = true
    else if (path === "list") await click("任务列表")
    else if (path === "cancel") await click("取消任务")
    else (path === "freeze" ? document : window).dispatchEvent(new Event(path))
    stale.click()
    await settle()
    expect(stream.cancel).toHaveBeenCalledOnce()
    expect(requests("runTaskForeground")).toHaveLength(1)
    expect(requests("stopTaskForeground")).toEqual(requests("runTaskForeground"))
    expect(requests("cancelTask")).toHaveLength(0)
    expect(requests("respondTaskApproval")).toHaveLength(0)
  },
)

it("rejects late approval delivery after the foreground run ends during a short read", async () => {
  await runNotes()
  snapshot = { ...task, waitReason: "approval", approval }
  await click("刷新")
  const review = delayed()
  call.mockReturnValueOnce(review.pending)
  await click("查看审批")
  stream.reject(new Error("companion/task-outcome-unknown"))
  await settle()
  expect(requests("task")).toHaveLength(2)
  review.resolve(approvalEvent)
  await settle()
  expect(dialog.querySelector(".request-card")).toBeNull()
  expect(requests("task")).toHaveLength(3)
  expect(dialog.textContent).toContain("勿重复提交")
  expect(requests("runTaskForeground")).toHaveLength(1)
})

it("drops the original grant when a refresh observes a new revision", async () => {
  await runNotes()
  snapshot = { ...task, taskRev: 2 }
  await click("刷新")
  expect(requests("stopTaskForeground")).toEqual(requests("runTaskForeground"))
  expect(stream.cancel).toHaveBeenCalledOnce()
  expect(control("停止前台运行")).toBeUndefined()
})

it("stops during a pending refresh without unlocking a late card", async () => {
  await runNotes()
  const read = delayed()
  call.mockReturnValueOnce(read.pending)
  await click("刷新")
  const stop = control("停止前台运行")!
  expect(stop.closest("[inert]")).toBeNull()
  await click("停止前台运行")
  expect(stream.cancel).toHaveBeenCalledOnce()
  expect(requests("stopTaskForeground")).toHaveLength(1)
  read.resolve({ ...task, approval })
  await settle()
  expect(control("查看审批")).toBeUndefined()
  expect(requests("task")).toHaveLength(3)
  expect(control("前台运行")).toBeDefined()
})

it("withdraws on visible window blur before hiding and never reuses the old approval", async () => {
  await runNotes()
  await approve()
  const stale = control("仅允许这一次")!
  const hidden = vi.spyOn(document, "hidden", "get").mockReturnValue(false)
  window.dispatchEvent(new Event("blur"))
  expect(stream.cancel).toHaveBeenCalledOnce()
  expect(stale.isConnected).toBe(false)
  stale.click()
  hidden.mockReturnValue(true)
  document.dispatchEvent(new Event("visibilitychange"))
  hidden.mockReturnValue(false)
  document.dispatchEvent(new Event("visibilitychange"))
  window.dispatchEvent(new Event("focus"))
  await settle()
  expect(stream.cancel).toHaveBeenCalledOnce()
  expect(requests("stopTaskForeground")).toEqual(requests("runTaskForeground"))
  expect(requests("runTaskForeground")).toHaveLength(1)
  expect(requests("respondTaskApproval")).toHaveLength(0)
  expect(requests("cancelTask")).toHaveLength(0)
  expect(control("查看审批")).toBeUndefined()
})

it("keeps continue approvals independent of window blur", async () => {
  snapshot = { ...task, agreement: { ...task.agreement, afterExit: "continue" }, approval, waitReason: "approval" }
  await open()
  await click("整理待办 · 等待中")
  await click("查看审批")
  window.dispatchEvent(new Event("blur"))
  window.dispatchEvent(new Event("focus"))
  await click("拒绝")
  expect(requests("respondTaskApproval")).toEqual([
    { ...target, approval, occurrence: "occurrence", decision: "rejected" },
  ])
  expect(requests("stopTaskForeground")).toHaveLength(0)
  expect(requests("cancelTask")).toHaveLength(0)
})
