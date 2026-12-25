// @vitest-environment jsdom
import { afterEach, beforeEach, expect, test, vi } from "vitest"
import { rpc, subscribe } from "../api"
import type { ToolContext } from "../shell"
import { schedules, tasks } from "./tasks"

vi.mock("../api", () => ({
  rpc: vi.fn(),
  subscribe: vi.fn(),
  api: {
    sessions: async () => [
      { sessionId: "s", title: "Session" },
      { sessionId: "b", title: "Another" },
    ],
  },
}))

const root = document.createElement("section")
const ctx = {} as ToolContext
beforeEach(() => {
  document.body.append(root)
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
})
afterEach(() => {
  root.replaceChildren()
  document.body.replaceChildren()
  vi.resetAllMocks()
})

function click(label: string) {
  const button = [...root.querySelectorAll("button")].find(b => b.textContent === label)
  if (!button) throw new Error("button unavailable: " + label)
  button.click()
}

const goal = {
  id: "g",
  revision: 7,
  objective: "read",
  phase: "active",
  activation: "armed",
  roundsStarted: 0,
  maxGoalRounds: 2,
}

test("a goal update addresses exactly the displayed revision, leaving the job alive on unmount", async () => {
  const stop = vi.fn()
  vi.mocked(subscribe).mockReturnValue(stop)
  vi.mocked(rpc)
    .mockResolvedValueOnce(goal)
    .mockResolvedValueOnce({})
    .mockResolvedValueOnce({ ...goal, phase: "paused" })
  const dispose = tasks.mount(root, ctx)
  await vi.waitFor(() => expect(root.textContent).toContain("暂停"))
  click("暂停")
  await vi.waitFor(() => expect(root.textContent).toContain("继续"))
  expect(rpc).toHaveBeenCalledWith("goals/pause", { agentId: "s", ref: { id: "g", revision: 7 } })
  if (dispose) dispose()
  expect(stop).toHaveBeenCalledTimes(2)
  expect(rpc).not.toHaveBeenCalledWith("job/kill", expect.anything())
})

async function observe() {
  vi.mocked(subscribe).mockImplementation(() => vi.fn())
  vi.mocked(rpc).mockResolvedValueOnce(goal)
  const dispose = tasks.mount(root, ctx)
  await vi.waitFor(() => expect(root.textContent).toContain("保存修改"))
  expect(subscribe).toHaveBeenNthCalledWith(
    1,
    "goal",
    { agentId: "s" },
    expect.any(Function),
    expect.any(Function),
    undefined,
    expect.any(Function),
  )
  const change = vi.mocked(subscribe).mock.calls[0][2]
  const text = root.querySelector("textarea")!
  const limit = root.querySelector("input")!
  return { dispose, change, text, limit }
}

test("activation and rounds refresh without replacing the editor; revision changes require a review", async () => {
  const { dispose, change, text, limit } = await observe()
  text.value = "pending"
  text.focus()
  text.setSelectionRange(2, 4)
  limit.value = "12"
  vi.mocked(rpc).mockResolvedValueOnce({ ...goal, roundsStarted: 1, activation: "disarmed" })
  await change(true)
  expect(root.textContent).toContain("自动轮次 1 / 2")
  expect(root.textContent).toContain("继续")
  expect(root.textContent).not.toContain("暂停")
  expect(document.activeElement).toBe(text)
  expect(text.selectionStart).toBe(2)
  const newer = { ...goal, revision: 8, objective: "changed elsewhere" }
  vi.mocked(rpc).mockResolvedValueOnce(newer)
  await change(true)
  expect(root.textContent).toContain("changed elsewhere")
  expect(root.textContent).not.toContain("保存修改")
  expect(text.value).toBe("pending")
  expect(limit.value).toBe("12")
  click("保留修改并继续编辑")
  vi.mocked(rpc)
    .mockResolvedValueOnce({})
    .mockResolvedValueOnce({ ...newer, revision: 9, objective: "pending", maxGoalRounds: 12 })
  click("保存修改")
  await vi.waitFor(() => expect(root.textContent).toContain("自动轮次 0 / 12"))
  expect(rpc).toHaveBeenCalledWith("goals/edit", {
    agentId: "s",
    ref: { id: "g", revision: 8 },
    request: { objective: "pending", maxGoalRounds: 12 },
  })
  if (dispose) dispose()
})

function clearDialog() {
  click("清除目标")
  const dialog = document.querySelector("dialog")!
  expect(dialog.open).toBe(true)
  const find = (label: string) => [...dialog.querySelectorAll("button")].find(b => b.textContent === label)!
  return { dialog, confirm: find("确定"), cancel: find("取消"), retry: find("刷新") }
}

test("clear confirmation waits for the same revision and never submits by itself", async () => {
  const { dispose, change } = await observe()
  const { dialog, confirm } = clearDialog()
  vi.mocked(rpc).mockResolvedValueOnce({ ...goal, roundsStarted: 1 })
  const reading = change(true)
  expect(confirm.disabled).toBe(true)
  confirm.click()
  await reading
  expect(dialog.open).toBe(true)
  expect(confirm.disabled).toBe(false)
  expect(rpc).not.toHaveBeenCalledWith("goals/clear", expect.anything())
  vi.mocked(rpc).mockResolvedValueOnce({}).mockResolvedValueOnce(null)
  confirm.click()
  confirm.click()
  await vi.waitFor(() => expect(root.textContent).toContain("创建目标"))
  expect(dialog.open).toBe(false)
  expect(rpc).toHaveBeenCalledWith("goals/clear", { agentId: "s", ref: { id: "g", revision: 7 } })
  expect(rpc).toHaveBeenCalledTimes(4)
  if (dispose) dispose()
})

test("read failure keeps confirmation disabled until refresh, and a failed clear can be retried explicitly", async () => {
  const { dispose, change } = await observe()
  const { dialog, confirm, retry } = clearDialog()
  vi.mocked(rpc).mockRejectedValueOnce(new Error("offline"))
  await change(true)
  expect(dialog.textContent).toContain("offline")
  expect(confirm.disabled).toBe(true)
  expect(retry.hidden).toBe(false)
  vi.mocked(rpc).mockResolvedValueOnce(goal)
  retry.click()
  await vi.waitFor(() => expect(confirm.disabled).toBe(false))
  expect(retry.hidden).toBe(true)
  expect(dialog.textContent).not.toContain("offline")
  vi.mocked(rpc).mockRejectedValueOnce(new Error("rejected")).mockResolvedValueOnce(goal)
  confirm.click()
  await vi.waitFor(() => expect(dialog.textContent).toContain("rejected"))
  expect(dialog.open).toBe(true)
  expect(confirm.disabled).toBe(false)
  expect(rpc).toHaveBeenCalledTimes(5)
  vi.mocked(rpc).mockResolvedValueOnce({}).mockResolvedValueOnce(null)
  confirm.click()
  await vi.waitFor(() => expect(dialog.open).toBe(false))
  expect(rpc).toHaveBeenCalledTimes(7)
  if (dispose) dispose()
})

test("revision changes, cancellation and leaving the page retire pending confirmations", async () => {
  const { dispose, change } = await observe()
  const newer = { ...goal, revision: 8 }
  vi.mocked(rpc).mockResolvedValue(newer)
  const stale = clearDialog()
  await change(true)
  expect(stale.dialog.open).toBe(false)
  const cancelled = clearDialog()
  const pending = change(true)
  cancelled.cancel.click()
  await pending
  expect(cancelled.dialog.open).toBe(false)
  const left = clearDialog()
  const last = change(true)
  if (dispose) dispose()
  await last
  expect(left.dialog.open).toBe(false)
  for (const view of [stale, cancelled, left]) view.confirm.click()
  expect(rpc).not.toHaveBeenCalledWith("goals/clear", expect.anything())
})

test("a cleared or replaced goal cannot inherit an old draft or confirmation", async () => {
  const { dispose, change, text } = await observe()
  text.value = "unsent"
  const { dialog, confirm } = clearDialog()
  vi.mocked(rpc).mockResolvedValueOnce(null)
  await change(true)
  expect(dialog.open).toBe(false)
  expect(text.value).toBe("unsent")
  expect(root.textContent).not.toContain("创建目标")
  confirm.click()
  expect(rpc).not.toHaveBeenCalledWith("goals/clear", expect.anything())
  vi.mocked(rpc).mockResolvedValueOnce({ ...goal, id: "replacement", objective: "new goal" })
  await change(true)
  expect(root.textContent).toContain("new goal")
  expect(root.textContent).not.toContain("保留修改并继续编辑")
  expect(root.textContent).not.toContain("保存修改")
  click("放弃修改")
  expect(text.value).toBe("new goal")
  confirm.click()
  expect(rpc).not.toHaveBeenCalledWith("goals/clear", expect.anything())
  if (dispose) dispose()
})

test("change signals coalesce, superseded reads never render and failure prevents stale writes", async () => {
  const { dispose, change, text } = await observe()
  let release!: (value: unknown) => void
  vi.mocked(rpc)
    .mockReturnValueOnce(
      new Promise(resolve => {
        release = resolve
      }),
    )
    .mockResolvedValueOnce({ ...goal, objective: "latest", revision: 11 })
  const pending = change(true)
  change(true)
  change(true)
  click("暂停")
  expect(rpc).toHaveBeenCalledTimes(2)
  release({ ...goal, objective: "obsolete", revision: 8 })
  await pending
  expect(text.value).toBe("latest")
  expect(rpc).toHaveBeenCalledTimes(3)
  vi.mocked(rpc).mockRejectedValueOnce(new Error("server offline"))
  await change(true)
  expect(root.textContent).toContain("server offline")
  click("暂停")
  expect(rpc).not.toHaveBeenCalledWith("goals/pause", expect.anything())
  if (dispose) dispose()
})

test("a failed edit always rereads, keeps draft and never replays the write", async () => {
  const { dispose, text } = await observe()
  text.value = "proposed"
  vi.mocked(rpc)
    .mockRejectedValueOnce(new Error("gateway/internal"))
    .mockResolvedValueOnce({ ...goal, revision: 8, objective: "server" })
  click("保存修改")
  await vi.waitFor(() => expect(root.textContent).toContain("server"))
  expect(root.textContent).toContain("gateway/internal")
  expect(text.value).toBe("proposed")
  expect(rpc).toHaveBeenCalledTimes(3)
  expect(rpc).toHaveBeenLastCalledWith("goals/get", { agentId: "s" })
  if (dispose) dispose()
})

test("switch, refresh and unmount retire each observer and isolate unfinished drafts and late reads", async () => {
  const { dispose, change, text } = await observe()
  const stops = vi.mocked(subscribe).mock.results
  text.value = "draft s"
  let release!: (value: unknown) => void
  vi.mocked(rpc).mockReturnValueOnce(
    new Promise(resolve => {
      release = resolve
    }),
  )
  const pending = change(true)
  const select = root.querySelector("select")!
  function choose(id: string) {
    select.value = id
    select.dispatchEvent(new Event("change"))
  }
  vi.mocked(rpc).mockResolvedValueOnce({ ...goal, objective: "session b" })
  choose("b")
  await vi.waitFor(() => expect(root.querySelector("textarea")!.value).toBe("session b"))
  expect(stops[0].value).toHaveBeenCalledTimes(1)
  expect(stops[1].value).toHaveBeenCalledTimes(1)
  release({ ...goal, objective: "late" })
  await pending
  change(true)
  expect(rpc).toHaveBeenLastCalledWith("goals/get", { agentId: "b" })
  expect(root.querySelector("textarea")!.value).toBe("session b")
  vi.mocked(rpc).mockResolvedValue(goal)
  choose("s")
  await vi.waitFor(() => expect(root.textContent).toContain("保存修改"))
  expect(root.querySelector("textarea")!.value).toBe("draft s")
  click("刷新")
  await vi.waitFor(() => expect(root.textContent).toContain("保存修改"))
  expect(root.querySelector("textarea")!.value).toBe("draft s")
  if (dispose) dispose()
  expect(stops.length).toBe(8)
  for (const result of stops) expect(result.value).toHaveBeenCalledTimes(1)
  vi.mocked(subscribe).mock.calls[6][2](true)
  expect(rpc).toHaveBeenCalledTimes(5)
})

test("schedule edit uses the catalog revision and renders only the reloaded state", async () => {
  const task = {
    id: "t",
    title: "Daily",
    prompt: "status",
    kind: "every",
    everySeconds: 600,
    scheduledAt: "2027-04-01T12:00:00Z",
    target: { kind: "new" },
    status: "active",
    updatedAt: "rev",
  }
  vi.mocked(rpc)
    .mockResolvedValueOnce([task])
    .mockResolvedValueOnce({ id: "t" })
    .mockResolvedValueOnce([{ ...task, status: "paused" }])
  schedules.mount(root, ctx)
  await vi.waitFor(() => expect(root.textContent).toContain("Daily"))
  click("暂停")
  await vi.waitFor(() => expect(root.textContent).toContain("恢复"))
  expect(rpc).toHaveBeenNthCalledWith(2, "schedule/edit", {
    request: { id: "t", action: "update", expectedUpdatedAt: "rev", patch: { active: false } },
  })
  expect(rpc).toHaveBeenLastCalledWith("schedule/catalog")
})
