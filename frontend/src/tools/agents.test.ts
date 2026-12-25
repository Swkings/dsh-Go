// @vitest-environment jsdom
import { afterEach, expect, test, vi } from "vitest"
import { agent, api, onAgent } from "../api"
import type { ToolContext } from "../shell"
import { AgentTranscript } from "./agentTranscript"
import { agents } from "./agents"
import { hive } from "./hive"
import { remoteAccount } from "./remoteAccount"
import { pairedAgents, pairedHive } from "./pairedAgents"

vi.mock("../api", () => ({ agent: vi.fn(), onAgent: vi.fn(), api: { remote: vi.fn() } }))
vi.mock("qrcode", () => ({ default: { toCanvas: () => document.createElement("canvas") } }))

const dispatch = (data: Record<string, unknown>) => vi.mocked(onAgent).mock.calls[0][0](data)
const call = vi.mocked(agent)
const ctx = { notify: vi.fn() } as unknown as ToolContext

function mount(tool: typeof agents) {
  const root = document.createElement("section")
  document.body.append(root)
  vi.mocked(onAgent).mockReturnValue(vi.fn())
  const off = tool.mount(root, ctx)
  return { root, off }
}

function click(root: HTMLElement, label: string) {
  const control = [...root.querySelectorAll("button")].find(node => node.textContent === label)
  expect(control, label).toBeDefined()
  control!.click()
}

afterEach(() => {
  vi.useRealTimers()
  vi.resetAllMocks()
  document.body.replaceChildren()
})

test("pairing expiry removes the QR even while someone is entering a code", async () => {
  vi.useFakeTimers()
  const pairing = { status: "created", expiresAt: Date.now() + 4500 }
  const remote = vi
    .mocked(api.remote)
    .mockResolvedValueOnce({ pairing: { ...pairing, qrText: "local-only" } })
    .mockResolvedValue({ pairing })
  const { root, off } = mount(remoteAccount)
  await vi.advanceTimersByTimeAsync(0)
  const input = root.querySelector("input")!
  input.focus()
  input.value = "12"
  await vi.advanceTimersByTimeAsync(4000)
  expect(document.activeElement).toBe(input)
  expect(root.querySelector("canvas")).not.toBeNull()
  await vi.advanceTimersByTimeAsync(500)
  expect(remote).toHaveBeenCalledTimes(2)
  expect(root.querySelector("canvas")).toBeNull()
  expect(root.textContent).toContain("已过期")
  off?.()
})

test("a committed attempt replaces deltas, retains reasoning and ignores late fragments", () => {
  const state = new AgentTranscript()
  const delta = { type: "assistant.delta", attemptId: "1", delta: { kind: "text", text: "partial" } }
  state.apply({ events: [delta] })
  state.apply({
    events: [
      {
        type: "assistant.message",
        attemptId: "1",
        blocks: [
          { type: "text", text: "answer" },
          { type: "reasoning", text: "why" },
        ],
      },
      delta,
    ],
  })
  expect([...state.messages.values()]).toEqual([{ role: "assistant", text: "answer", reasoning: "why" }])
})

test("opening orders the snapshot before matching pushes and targets only the observed turn", async () => {
  const attachment = {
    key: "agent/a",
    instanceId: "one",
    backendId: "agent",
    capabilities: {},
    events: [{ type: "user.message", id: "u", text: "question" }],
  }
  call
    .mockResolvedValueOnce({ backends: [], live: [attachment] })
    .mockImplementationOnce(async () => {
      dispatch({
        op: "events",
        key: attachment.key,
        instanceId: "other",
        events: [{ type: "notice", text: "stale" }],
      })
      dispatch({
        op: "events",
        key: attachment.key,
        instanceId: "one",
        activeTurn: { turnToken: 6 },
        events: [
          { type: "assistant.delta", attemptId: "a", delta: { kind: "text", text: "answer" } },
          { type: "permission.request", request: { requestId: "p", toolName: "read" } },
        ],
      })
      return attachment
    })
    .mockResolvedValue({})
  const { root, off } = mount(agents)
  await vi.waitFor(() => expect(root.textContent).toContain("继续"))
  click(root, "继续")
  await vi.waitFor(() => expect(root.textContent).toContain("仅允许一次"))
  expect(root.querySelector(".agent-log")?.textContent).toEqual("questionanswer")
  expect(call).toHaveBeenCalledTimes(2)
  click(root, "仅允许一次")
  expect(call).toHaveBeenLastCalledWith("permission", {
    key: attachment.key,
    requestId: "p",
    decision: { kind: "allow-once" },
  })
  dispatch({
    ...attachment,
    op: "events",
    activeTurn: { turnToken: 6 },
    events: [{ type: "permission.settled", requestId: "p" }],
  })
  expect(root.textContent).not.toContain("仅允许一次")
  const notice = document.createElement("div")
  notice.id = "notice"
  document.body.append(notice)
  root.querySelector<HTMLButtonElement>('[aria-label="停止生成"]')!.click()
  expect(call).toHaveBeenLastCalledWith("cancel", {
    key: attachment.key,
    target: { instanceId: "one", turnToken: 6 },
  })
  off?.()
  expect(call).toHaveBeenLastCalledWith("detach", { key: attachment.key })
})

test("the host's RoomLog folds competing task branches and reports removal", async () => {
  call.mockResolvedValue({})
  const { root, off } = mount(hive)
  const watch = call.mock.calls[0][1]!.watch
  dispatch({ op: "hive", name: "hive", watch, entries: [{ room: "r", title: "Example" }] })
  click(root, "Example")
  expect(call).toHaveBeenLastCalledWith("hive-room", { watch, room: "r" })
  dispatch({
    op: "hive",
    watch,
    name: "t/r",
    entries: [
      { id: "rev1", at: [1, "a"], by: "you", add: { id: "test", title: "Review" } },
      { id: "rev2", at: [2, "a"], on: "rev1", change: { state: "done", result: "Accepted" } },
      { id: "rev3", at: [3, "b"], on: "rev1", change: { state: "doing" } },
    ],
  })
  expect(root.textContent).toContain("已完成")
  expect(root.textContent).toContain("Accepted")
  dispatch({ op: "hive", name: "hive", watch, entries: [{ room: "r", deleted: true }] })
  expect(root.textContent).not.toContain("Example")
  off?.()
  await vi.waitFor(() => expect(call).toHaveBeenLastCalledWith("hive-stop", { watch }))
})

function versionDialogs() {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.remove()
  }
  vi.useFakeTimers()
}

test("repair requires confirmation for the same installed release and refreshes the host", async () => {
  versionDialogs()
  const current = { id: "2.1.4+7", hash: "same" }
  const versions = { current, bundled: current }
  call
    .mockRejectedValueOnce(new Error("host-incomplete"))
    .mockResolvedValueOnce({ ...versions, repairable: true, incomplete: true })
    .mockResolvedValueOnce({ ...versions, running: current.hash, online: true })
    .mockResolvedValueOnce({ backends: [], live: [] })
  const { root, off } = mount(agents)
  await vi.advanceTimersByTimeAsync(0)
  expect(root.textContent).toContain("检查修复选项")
  click(root, "主机版本")
  await vi.advanceTimersByTimeAsync(0)
  click(document.body, "修复主机")
  expect(call).toHaveBeenLastCalledWith("host-status")
  click(document.body, "确定")
  expect(call).toHaveBeenLastCalledWith("host-repair", current)
  await vi.advanceTimersByTimeAsync(0)
  expect(document.body.textContent).toContain("正在运行随应用提供的主机")
  expect(root.textContent).toContain("0 个已安装")
  off?.()
})

test("upgrading requires confirmation and tracks the supervisor's fallback without replay", async () => {
  versionDialogs()
  const current = { id: "1.0.0", hash: "old" }
  const bundled = { id: "2.0.0", hash: "new" }
  const versions = { current, bundled, online: true, running: current.hash }
  const inventory = { backends: [], live: [] }
  call
    .mockResolvedValueOnce(inventory)
    .mockResolvedValueOnce({ ...versions, available: true })
    .mockResolvedValueOnce({ ...versions, current: bundled, previous: current, restarting: true })
    .mockResolvedValueOnce({ ...versions, failed: bundled.hash })
    .mockResolvedValueOnce(inventory)
  const { root, off } = mount(agents)
  click(root, "主机版本")
  await vi.advanceTimersByTimeAsync(0)
  click(document.body, "升级主机")
  expect(call).toHaveBeenLastCalledWith("host-status")
  click(document.body, "确定")
  expect(call).toHaveBeenLastCalledWith("host-update", current)
  await vi.advanceTimersByTimeAsync(2000)
  expect(document.body.textContent).toContain("已退回上一版")
  expect(document.body.textContent).not.toContain("升级主机")
  expect(call.mock.calls.filter(([op]) => op === "host-update")).toHaveLength(1)
  off?.()
})

test("the login poll preserves a pending answer and native actions use the observed challenge", async () => {
  versionDialogs()
  const backend = { id: "claude", label: "Claude", installed: true }
  const challenge = { loginId: "active", site: "claude.ai", state: "waiting", input: "code" }
  call
    .mockResolvedValueOnce({ backends: [backend], live: [] })
    .mockResolvedValueOnce({ ...challenge, auth: "unknown" })
    .mockResolvedValueOnce(challenge)
    .mockResolvedValueOnce({})
    .mockResolvedValueOnce({ state: "completed" })
    .mockResolvedValueOnce({ backends: [backend], live: [] })
  const { root, off } = mount(agents)
  await vi.advanceTimersByTimeAsync(0)
  click(root, "账号登录")
  await vi.advanceTimersByTimeAsync(0)
  const answer = document.querySelector<HTMLInputElement>('dialog input[type="password"]')!
  answer.value = "local-answer"
  await vi.advanceTimersByTimeAsync(2000)
  expect(answer.isConnected).toBe(true)
  click(document.body, "打开 claude.ai")
  expect(call).toHaveBeenLastCalledWith("auth-open", { backend: "claude", loginId: "active", site: "claude.ai" })
  await vi.advanceTimersByTimeAsync(0)
  click(document.body, "提交")
  expect(answer.value).toBe("")
  await vi.advanceTimersByTimeAsync(4000)
  expect(document.body.textContent).toContain("已登录")
  expect(document.body.textContent).not.toContain("local-answer")
  expect(call).toHaveBeenCalledTimes(6)
  off?.()
})

test("choosing a direct channel preserves live sessions until a separate confirmation", async () => {
  versionDialogs()
  const target = { backend: "codex", label: "Codex", liveCount: 1, installed: true }
  const channel = {
    id: "local",
    name: "Local",
    endpoints: { responses: "https://local.invalid" },
    models: [],
    uses: [],
    fits: ["codex"],
  }
  const inventory = { backends: [], live: [] }
  const snapshot = { channels: [channel], targets: [target] }
  call
    .mockResolvedValueOnce(inventory)
    .mockResolvedValueOnce(snapshot)
    .mockResolvedValueOnce({ restartRequired: true })
    .mockResolvedValueOnce(snapshot)
    .mockResolvedValueOnce(inventory)
    .mockResolvedValueOnce({ closedLive: 1 })
    .mockResolvedValueOnce(snapshot)
    .mockResolvedValueOnce(inventory)
  const { root, off } = mount(agents)
  click(root, "模型渠道")
  await vi.advanceTimersByTimeAsync(0)
  click(document.body, "启用")
  expect(call).toHaveBeenLastCalledWith("channels")
  click(document.body, "确定")
  const args = { channelId: "local", backend: "codex", on: true }
  expect(call).toHaveBeenLastCalledWith("channel-use", { ...args, restartLive: false })
  await vi.advanceTimersByTimeAsync(0)
  click(document.body, "结束旧会话")
  expect(call.mock.calls.filter(([op]) => op === "channel-use")).toHaveLength(1)
  click(document.body, "确定")
  expect(call).toHaveBeenLastCalledWith("channel-use", { ...args, restartLive: true })
  await vi.advanceTimersByTimeAsync(0)
  expect(document.body.textContent).toContain("已结束 1 个会话")
  off?.()
})

test("a paired tool never opens a local session or offers host management", async () => {
  const peer = { id: "connection-one", name: "Lab" }
  const snapshot = { key: "same", instanceId: "one", backendId: "agent", events: [], capabilities: {} }
  call
    .mockResolvedValueOnce(peer)
    .mockResolvedValueOnce({
      backends: [{ id: "codex", installed: true, install: { version: "1" } }],
      live: [snapshot],
    })
    .mockResolvedValueOnce(snapshot)
    .mockResolvedValue({})
  const { root, off } = mount(pairedAgents)
  await vi.waitFor(() => expect(root.textContent).toContain("继续"))
  expect(root.textContent).toContain("远端 Agent · Lab")
  const buttons = [...root.querySelectorAll("button")].map(b => b.textContent)
  for (const label of ["主机版本", "主机设置", "安装", "账号登录", "API 密钥", "模型渠道", "自定义 ACP"])
    expect(buttons).not.toContain(label)
  click(root, "继续")
  await vi.waitFor(() => expect(root.querySelector(".agent-log")).not.toBeNull())
  const push = {
    op: "events",
    key: "same",
    instanceId: "one",
    events: [{ type: "permission.request", request: { requestId: "p", toolName: "inspect" } }],
  }
  dispatch(push)
  dispatch({ paired: "connection-other", data: push })
  expect(root.textContent).not.toContain("仅允许一次")
  dispatch({ paired: peer.id, data: push })
  click(root, "仅允许一次")
  expect(call).toHaveBeenLastCalledWith("paired", {
    id: peer.id,
    op: "permission",
    args: { key: "same", requestId: "p", decision: { kind: "allow-once" } },
  })
  off?.()
  expect(call.mock.calls.every(([op]) => op === "paired-info" || op === "paired")).toBe(true)
})

test("the remote hive never falls back to the local computer when unpaired", async () => {
  call.mockRejectedValueOnce(new Error("gateway/pair-required"))
  const { root, off } = mount(pairedHive)
  await vi.waitFor(() => expect(root.textContent).toContain("请先配对"))
  expect(call.mock.calls).toEqual([["paired-info"]])
  expect(onAgent).not.toHaveBeenCalled()
  off?.()
})
