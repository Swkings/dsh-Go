// @vitest-environment jsdom
import { afterEach, beforeAll, beforeEach, expect, it, vi } from "vitest"
import { companionTasks } from "./companionTasks"

const companion = vi.hoisted(() => vi.fn())
const respond = vi.hoisted(() => vi.fn())
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({ Companion: companion }))
vi.mock("../api", () => ({ api: { respond } }))

const approval = {
  taskRev: 3,
  stepKey: "writeSheet",
  agentId: "agent",
  eventId: "wire",
  callId: null,
  approvalId: "audit",
}
const task = {
  kind: "host.receipts_to_sheet",
  taskId: "task",
  hostExecutionId: "run",
  updatedAtMs: 100,
  taskRev: 3,
  approval,
  cancelRequested: false,
  state: "waiting",
  agreement: { afterExit: "continue", args: { outputName: "sheet.xlsx" } },
  steps: [],
  artifacts: [],
}
const target = {
  connection: "active",
  hostStoreId: "store",
  taskId: "task",
  hostExecutionId: "run",
  kind: task.kind,
  expectedTaskRev: 3,
  approval,
}
const event = {
  type: "approval",
  sessionId: "agent",
  toolName: "companion.receipts.writeSheet",
  eventId: "occurrence",
  reason: "<img>仅写入 sheet.xlsx",
}
const control = (text: string) => [...document.querySelectorAll("button")].find(b => b.textContent === text)
const requests = (op: string) => companion.mock.calls.filter(([name]) => name === op).map(([, body]) => body)
async function click(text: string) {
  control(text)!.click()
  await vi.advanceTimersByTimeAsync(0)
}
async function show(overrides = {}) {
  const dialog = companionTasks("active")
  await vi.advanceTimersByTimeAsync(0)
  companion.mockResolvedValueOnce({ ...task, ...overrides })
  await click("整理票据 · 等待中")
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
  companion.mockImplementation(async (op: string) => {
    if (op === "taskCapabilities") return { durableAcceptance: true, hostStoreId: "store", kinds: [task.kind] }
    if (op === "tasks") return { tasks: [task] }
    if (op === "taskApproval") return { event }
    if (op === "respondTaskApproval") return { submitted: true }
    throw new Error("unexpected operation")
  })
})
afterEach(() => {
  expect(respond).not.toHaveBeenCalled()
  companion.mockReset()
  document.body.replaceChildren()
  vi.useRealTimers()
})

it.each([
  ["拒绝", "rejected"],
  ["仅允许这一次", "allowed-once"],
])("reviews the current task before %s", async (label, decision) => {
  const dialog = await show()
  expect(dialog.querySelector(".request-card")).toBeNull()
  await click("查看审批")
  expect(requests("taskApproval")).toEqual([target])
  expect(dialog.querySelector(".request-card")?.textContent).toContain("<img>仅写入 sheet.xlsx")
  expect(dialog.querySelector("img")).toBeNull()
  expect(requests("respondTaskApproval")).toHaveLength(0)
  const submit = control(label)!
  submit.click()
  submit.click()
  await vi.advanceTimersByTimeAsync(0)
  expect(requests("respondTaskApproval")).toEqual([{ ...target, occurrence: "occurrence", decision }])
  expect(dialog.textContent).toContain("已提交审批决定")
  expect(dialog.querySelector(".request-card")).toBeNull()
})

it.each([
  { cancelRequested: true },
  { state: "running" },
  { taskRev: 4 },
  { kind: "host.notes_to_todo", agreement: { afterExit: "pause", args: {} } },
  { kind: "host.compare_drafts" },
])("does not offer stale or unowned requests %o", async overrides => {
  await show(overrides)
  expect(control("查看审批")).toBeUndefined()
  expect(requests("taskApproval")).toHaveLength(0)
})

it.each([
  ["dsh/request-not-pending", "请求已失效"],
  ["companion/task-conflict", "操作未完成"],
  ["companion/task-outcome-unknown", "勿重复提交"],
])("retires the card without replay after %s", async (error, message) => {
  const dialog = await show()
  await click("查看审批")
  companion.mockRejectedValueOnce(new Error(error))
  await click("拒绝")
  expect(requests("respondTaskApproval")).toHaveLength(1)
  expect(dialog.textContent).toContain(message)
  expect(dialog.querySelector(".request-card")).toBeNull()
})

it("cannot answer a detached card or resurrect one after the dialog closes", async () => {
  const dialog = await show()
  await click("查看审批")
  const detached = control("仅允许这一次")!
  companion.mockResolvedValueOnce(task)
  await click("刷新")
  detached.click()
  await vi.advanceTimersByTimeAsync(0)
  expect(requests("respondTaskApproval")).toHaveLength(0)
  let resolve!: (value: object) => void
  const cancel = vi.fn()
  companion.mockReturnValueOnce(
    Object.assign(
      new Promise(done => {
        resolve = done
      }),
      { cancel },
    ),
  )
  await click("查看审批")
  dialog.close()
  resolve({ event })
  await vi.advanceTimersByTimeAsync(0)
  expect(cancel).toHaveBeenCalledOnce()
  expect(dialog.querySelector(".request-card")).toBeNull()
})
