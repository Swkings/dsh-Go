// @vitest-environment jsdom
import { beforeEach, afterEach, expect, test, vi } from "vitest"
import { agent } from "../api"
import { applyLanguage, languages } from "../i18n"
import { agentChat } from "./agentChat"
import { AgentTranscript, type Frame } from "./agentTranscript"

vi.mock("../api", () => ({ agent: vi.fn(), api: {} }))

const call = vi.mocked(agent)
const flush = () => vi.advanceTimersByTimeAsync(0)
const binding = { key: "test/job", instanceId: "live", taskScope: "attached" }
const job = { type: "task.start", taskId: "test", description: "Build", taskRevision: 1 }
const lane = {
  type: "subagent.start",
  parentCallId: "invoke",
  agentId: "test",
  description: "Scout",
  taskRevision: 2,
}
const caps = { tasks: true, subagents: true, subagentHistory: true, scopedTasks: 1 }
function mount(events: Frame[], capabilities: Frame = caps, peer?: string) {
  const root = document.querySelector("main")!
  return agentChat(
    root,
    { ...binding, events, capabilities, backendId: "test" },
    vi.fn(),
    { agent, onAgent: vi.fn(), peer },
    { backends: [], draft: "", handoff: vi.fn() },
  )
}
function get(selector: string) {
  const node = document.querySelector<HTMLButtonElement>(selector)
  expect(node, selector).not.toBeNull()
  return node!
}
function label(value: string) {
  const node = [...document.querySelectorAll<HTMLButtonElement>("dialog[open] button")].find(
    v => v.textContent === value,
  )
  expect(node, value).toBeDefined()
  return node!
}
function open(selector = ".agent-task-row") {
  get(".agent-task-list").click()
  get(selector).click()
}

beforeEach(() => {
  vi.useFakeTimers()
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
  document.body.innerHTML = "<main></main><div id='notice'></div>"
})
afterEach(() => {
  document.body.replaceChildren()
  vi.useRealTimers()
  vi.resetAllMocks()
})

test("agent_transcript.dart separates nested child attempts and resolves the owning lane after a re-key", () => {
  const state = new AgentTranscript()
  state.apply({
    events: [
      { type: "assistant.message", attemptId: "a", blocks: [{ type: "text", text: "parent" }] },
      { ...lane, agentId: "invoke" },
      { type: "tool.call", callId: "inner", parentCallId: "invoke", name: "Read", argsJson: "private" },
      lane,
      { ...lane, parentCallId: "other", agentId: "tester" },
      { ...lane, parentCallId: "helper", agentId: "child", parentAgentId: "test" },
      { ...lane, parentCallId: "stray", agentId: "orphan", parentAgentId: "gone" },
      { type: "assistant.delta", attemptId: "a", parentCallId: "invoke", delta: { kind: "text", text: "draft" } },
      {
        type: "assistant.message",
        attemptId: "a",
        parentCallId: "invoke",
        blocks: [
          { type: "reasoning", text: "private" },
          { type: "text", text: "done" },
        ],
      },
      { type: "subagent.progress", agentId: "test", lastTool: "Read", usage: { toolUses: 2, total: 50 } },
      { type: "subagent.end", agentId: "test", status: "completed", summary: "ok", usage: { durationMs: 1900 } },
      { type: "permission.request", parentCallId: "invoke", request: { requestId: "approval" } },
    ],
  })
  expect([...state.messages.values()].map(m => m.text)).toEqual(["parent"])
  expect([...state.requests.keys()]).toEqual(["approval"])
  const tree = state.tasks.laneTree
  expect(tree.map(row => [row.lane.id, row.depth])).toEqual([
    ["test", 0],
    ["child", 1],
    ["tester", 0],
    ["orphan", 0],
  ])
  expect(tree[0].lane).toMatchObject({
    summary: "ok",
    lastTool: "Read",
    status: "completed",
    tools: 2,
    tokens: 50,
    duration: 1900,
  })
  expect([...tree[0].lane.messages.values()]).toEqual([
    { role: "tool", text: "Read" },
    { role: "assistant", text: "done" },
  ])
})

test("tasks.snapshot settles missing jobs, keeps visible background tasks in Dart order and bounds UTF-16 output", () => {
  const state = new AgentTranscript()
  state.apply({
    events: [
      job,
      { ...job, taskId: "second" },
      { ...job, taskId: "third" },
      { ...job, taskId: "fourth", background: false },
      { ...job, taskId: "internal", hidden: true },
      { ...job, taskId: "nested", parentCallId: "child" },
      { type: "task.output", taskId: "test", text: "start" + "🎧".repeat(32768) },
      {
        type: "task.update",
        taskId: "fourth",
        patch: { background: true, status: "pending", description: "ready", progress: "10%" },
      },
      { type: "task.end", taskId: "third", summary: "failed to build", status: "failed" },
      { type: "tasks.snapshot", taskIds: ["fourth", "second"] },
    ],
  })
  const list = state.tasks.jobsInOrder
  expect(list.map(task => [task.id, task.status])).toEqual([
    ["second", "running"],
    ["fourth", "pending"],
    ["third", "failed"],
    ["test", "completed"],
  ])
  expect(list[1]).toMatchObject({ label: "ready", summary: "10%" })
  expect(list[3].output).toEqual("🎧".repeat(32768))
})

test("the active Agent reads a missing tail on demand and awaits the host event after explicit stop", async () => {
  call.mockResolvedValueOnce({ text: "fetched" }).mockResolvedValueOnce({ stopped: true })
  const chat = mount([job, lane])
  expect(get(".agent-task-list").textContent).toContain("2/2")
  expect(call).not.toHaveBeenCalled()
  open()
  await flush()
  const args = { ...binding, taskId: "test", taskRevision: 1 }
  expect(call).toHaveBeenCalledExactlyOnceWith("task-output", args)
  expect(get(".agent-task-output").textContent).toEqual("fetched")
  get(".agent-task-stop").click()
  label("取消").click()
  expect(call).toHaveBeenCalledTimes(1)
  get(".agent-task-stop").click()
  label("确定").click()
  await flush()
  expect(call).toHaveBeenLastCalledWith("task-stop", args)
  expect(get(".agent-task-stop").disabled).toBe(true)
  expect(get(".agent-task-details").textContent).toContain("已请求停止")
  chat.apply({ events: [{ type: "task.end", taskId: "test", summary: "complete", status: "stopped" }] })
  expect(get(".agent-task-stop").hidden).toBe(true)
  expect(get(".agent-task-details").textContent).toContain("已停止")
  expect(get(".agent-task-list").textContent).toContain("1/2")
  chat.dispose()
  expect(document.querySelector("dialog")).toBeNull()
})

test("read-only child history prepends confirmed older pages, retries without losing content and cannot replay approval", async () => {
  call
    .mockResolvedValueOnce({ messages: [{ role: "assistant", text: "newer" }, { role: "request" }], nextPage: 8 })
    .mockRejectedValueOnce(new Error("sensitive detail"))
    .mockResolvedValueOnce({ messages: [{ role: "tool", text: "older" }] })
    .mockResolvedValueOnce({ stopped: false })
  const chat = mount([lane])
  open(".agent-lane-row")
  await flush()
  const args = { ...binding, agentId: "test", taskRevision: 2 }
  expect(call).toHaveBeenCalledExactlyOnceWith("subagent-history", args)
  expect(document.body.textContent).not.toContain("仅允许一次")
  get(".agent-task-older").click()
  await flush()
  expect(call).toHaveBeenLastCalledWith("subagent-history", { ...args, before: 8 })
  expect(document.body.textContent).not.toContain("sensitive detail")
  expect(document.body.textContent).toContain("newer")
  label("重试").click()
  await flush()
  expect(call).toHaveBeenLastCalledWith("subagent-history", { ...args, before: 8 })
  expect(get(".agent-task-details .agent-log").textContent).toMatch(/older.*newer/)
  expect(document.querySelector(".agent-task-older")).toBeNull()
  get(".agent-task-stop").click()
  label("确定").click()
  await flush()
  expect(call).toHaveBeenLastCalledWith("subagent-stop", args)
  expect(get(".agent-task-details").textContent).toContain("主机未接受")
  expect(get(".agent-task-stop").disabled).toBe(true)
  chat.dispose()
})

test("live output wins over a late history read and excludes commands, private notes and sensitive values", async () => {
  let release!: (value: Frame) => void
  call.mockImplementationOnce(
    () =>
      new Promise(resolve => {
        release = resolve
      }),
  )
  const chat = mount([
    lane,
    job,
    { type: "task.output", taskId: "test", text: "safe\ntoken=omit\n<dsh-note>omit</dsh-note>" },
  ])
  open()
  expect(get(".agent-task-output").textContent).toContain("safe")
  expect(document.body.textContent).not.toContain("omit")
  label("返回列表").click()
  get(".agent-lane-row").click()
  chat.apply({
    events: [
      { type: "tool.call", parentCallId: "invoke", callId: "hidden", name: "Read", argsJson: "omit" },
      {
        type: "assistant.message",
        parentCallId: "invoke",
        attemptId: "live",
        blocks: [{ type: "text", text: "visible <script>literal</script><think>omit</think>" }],
      },
    ],
  })
  release({ messages: [{ role: "assistant", text: "omit" }] })
  await flush()
  expect(document.body.textContent).not.toContain("omit")
  expect(document.body.textContent).toContain("visible <script>literal")
  expect(document.querySelector("script")).toBeNull()
  expect(get("main .agent-log").textContent).toBe("")
  expect(call).toHaveBeenCalledTimes(1)
  chat.dispose()
})

test.each(["replaced", "ended", "detached"])("a pending confirmation is invalid once %s", async mode => {
  const chat = mount([job, { type: "task.output", taskId: "test", text: "tail" }])
  open()
  get(".agent-task-stop").click()
  const stale = label("确定")
  if (mode === "detached") chat.dispose()
  else
    chat.apply({
      events: [mode === "ended" ? { type: "tasks.snapshot", taskIds: [] } : { ...job, taskRevision: 5 }],
    })
  stale.click()
  await flush()
  expect(call).not.toHaveBeenCalled()
  expect(document.querySelectorAll("dialog[open]").length).toBe(mode === "detached" ? 0 : 1)
  chat.dispose()
})

test.each([
  ["paired", caps, "remote"],
  ["legacy", { tasks: true, subagents: true }, ""],
  ["missing capabilities", { scopedTasks: 1 }, ""],
] as const)("%s stays read-only", async (_, flags, peer) => {
  const chat = mount([job, lane], flags, peer)
  open()
  expect(get(".agent-task-stop").hidden).toBe(true)
  label("返回列表").click()
  get(".agent-lane-row").click()
  expect(get(".agent-task-stop").hidden).toBe(true)
  await flush()
  expect(call).not.toHaveBeenCalled()
  chat.dispose()
})

test("streaming output keeps the task list keyboard target and clears it when the task moves to foreground", () => {
  const chat = mount([])
  expect(document.querySelector(".agent-task-list")).toBeNull()
  chat.apply({ events: [job] })
  get(".agent-task-list").click()
  const row = get(".agent-task-row")
  row.focus()
  chat.apply({ events: [{ type: "task.output", taskId: "test", text: "building" }] })
  expect(document.activeElement).toBe(row)
  chat.apply({ events: [{ type: "task.update", taskId: "test", patch: { background: false } }] })
  expect(document.querySelector("dialog")).toBeNull()
  expect(document.querySelector(".agent-task-list")).toBeNull()
  chat.dispose()
})

test("unacknowledged stop stays unconfirmed across closing and reopening the panel", async () => {
  call.mockRejectedValueOnce(new Error("private"))
  const chat = mount([job, { type: "task.output", taskId: "test", text: "tail" }])
  open()
  get(".agent-task-stop").click()
  label("确定").click()
  await flush()
  document.querySelector("dialog")!.close()
  open()
  expect(get(".agent-task-details").textContent).toContain("无法确认任务")
  expect(document.body.textContent).not.toContain("private")
  expect(get(".agent-task-stop").disabled).toBe(true)
  expect(call).toHaveBeenCalledTimes(1)
  chat.dispose()
})

test("task controls and counts are localized for all six languages", async () => {
  vi.useRealTimers()
  for (const lang of Object.keys(languages)) {
    await applyLanguage(lang)
    const chat = mount([job, { type: "task.output", taskId: "test", text: "x" }])
    open()
    expect(get(".agent-task-list").textContent).toContain("1/1")
    get(".agent-task-stop").click()
    if (lang !== "zh")
      expect(document.querySelector("dialog:last-child")?.textContent).not.toContain("停止后台任务")
    chat.dispose()
  }
  await applyLanguage("zh")
})
