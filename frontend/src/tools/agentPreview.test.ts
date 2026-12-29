// @vitest-environment jsdom
import { afterEach, beforeEach, expect, test, vi } from "vitest"
import { agent, onAgent } from "../api"
import type { ToolContext } from "../shell"
import { agents } from "./agents"
import { pairedAgents } from "./pairedAgents"

vi.mock("../api", () => ({ agent: vi.fn(), onAgent: vi.fn(), api: {} }))

const call = vi.mocked(agent)
const backend = "acp:dsh"
const saved = { id: "saved", title: "Earlier", cwd: "/work" }
const snapshot = {
  key: backend + "/saved",
  backendId: backend,
  instanceId: "one",
  capabilities: {},
  events: [{ type: "user.message", id: "u", text: "active" }],
}
const flush = () => vi.advanceTimersByTimeAsync(0)
const operations = () => call.mock.calls.map(([op]) => op)
const button = (label: string) => {
  const element = [...document.querySelectorAll("button")].find(b => b.firstChild?.textContent === label)
  expect(element, label).toBeDefined()
  return element!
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
  document.body.innerHTML = '<div id="notice"></div><main></main>'
  vi.mocked(onAgent).mockReturnValue(vi.fn())
})

afterEach(() => {
  document.body.replaceChildren()
  vi.useRealTimers()
  vi.resetAllMocks()
})

async function history(remote = false) {
  if (remote) call.mockResolvedValueOnce({ id: "peer", name: "Lab" })
  call
    .mockResolvedValueOnce({ backends: [{ id: backend, installed: true, resumable: true }], live: [] })
    .mockResolvedValueOnce({ sessions: [saved, { id: "second" }] })
    .mockResolvedValue({})
  const tool = remote ? pairedAgents : agents
  const off = tool.mount(document.querySelector("main")!, { notify: vi.fn() } as unknown as ToolContext)
  await flush()
  button(remote ? "恢复历史" : "查看历史").click()
  await flush()
  return off
}

test("a saved session attaches to its live instance without previewing or starting another process", async () => {
  const off = await history()
  call.mockResolvedValueOnce(snapshot)
  button(saved.title).click()
  await flush()
  expect(operations()).toEqual(["list", "sessions", "attach"])
  expect(call).toHaveBeenLastCalledWith("attach", { key: snapshot.key })
  expect(document.querySelector("dialog")).toBeNull()
  expect(document.querySelector(".agent-log")?.textContent).toBe("active")
  off?.()
})

test("dormant sessions stay read-only, including historical requests, until explicitly resumed", async () => {
  const off = await history()
  call.mockRejectedValueOnce(new Error("not-live")).mockResolvedValueOnce({
    hasEarlier: true,
    omitted: true,
    messages: [
      { role: "user", text: "hello" },
      { role: "assistant", text: "<img src=untrusted>" },
      { role: "tool", text: "read" },
      { role: "request" },
    ],
  })
  button(saved.title).click()
  await flush()
  expect(operations()).toEqual(["list", "sessions", "attach", "preview"])
  expect(call).toHaveBeenLastCalledWith("preview", { backend, sessionId: saved.id, cwd: saved.cwd })
  const dialog = document.querySelector("dialog")!
  for (const text of ["只读", "更早的内容未加载", "部分内容已隐藏", "<img src=untrusted>", "read", "历史审批或提问"]) {
    expect(dialog.textContent).toContain(text)
  }
  expect(dialog.querySelector("img, a, textarea, .agent-ask, .composer")).toBeNull()
  call.mockRejectedValueOnce(new Error("busy")).mockResolvedValueOnce(snapshot)
  button("启动并恢复").click()
  button("启动并恢复").click()
  await flush()
  expect(call).toHaveBeenLastCalledWith("open", {
    backend,
    target: { kind: "resume", sessionId: saved.id, cwd: saved.cwd },
  })
  expect(operations().filter(op => op === "open")).toHaveLength(1)
  expect(dialog.textContent).toContain("busy")
  expect(dialog.textContent).toContain("hello")
  button("启动并恢复").click()
  await flush()
  expect(document.querySelector("dialog")).toBeNull()
  expect(document.querySelector(".agent-log")?.textContent).toBe("active")
  off?.()
})

test.each([
  ["", "会话中暂无消息"],
  ["agent-preview-unreadable", "无法读取此会话"],
  ["unsupported", "不支持历史预览"],
  ["unknown-op", "不支持历史预览"],
])("empty or unavailable preview (%s) never auto-resumes", async (code, hint) => {
  const off = await history()
  call.mockRejectedValueOnce(new Error("not-live"))
  if (code) call.mockRejectedValueOnce(new Error(code))
  else call.mockResolvedValueOnce({ messages: [] })
  button("second").click()
  await flush()
  expect(call).toHaveBeenLastCalledWith("preview", { backend, sessionId: "second" })
  expect(document.querySelector("dialog")?.textContent).toContain(hint)
  expect(button("启动并恢复").disabled).toBe(false)
  off?.()
  expect(document.querySelector("dialog")).toBeNull()
  expect(operations()).not.toContain("open")
})

test("only a definite not-live error allows preview, and changing rows discards late history", async () => {
  const off = await history()
  let resolve!: (value: unknown) => void
  const pending = new Promise(done => (resolve = done))
  call
    .mockRejectedValueOnce(new Error("not-live"))
    .mockReturnValueOnce(pending)
    .mockRejectedValueOnce(new Error("host-changed"))
  button(saved.title).click()
  await flush()
  button("返回列表").click()
  button("second").click()
  await flush()
  resolve({ messages: [{ role: "assistant", text: "late" }] })
  await flush()
  expect(operations()).toEqual(["list", "sessions", "attach", "preview", "attach"])
  const dialog = document.querySelector("dialog")!
  expect(dialog.textContent).toContain("host-changed")
  expect(dialog.textContent).not.toContain("late")
  expect(dialog.textContent).not.toContain("启动并恢复")
  vi.mocked(onAgent).mock.calls[0][0]({ op: "disconnected" })
  expect(document.querySelector("dialog")).toBeNull()
  off?.()
})

test("closing during attach detaches a late snapshot without opening a chat", async () => {
  const off = await history()
  call.mockResolvedValueOnce(snapshot)
  button(saved.title).click()
  document.querySelector("dialog")!.close()
  await flush()
  expect(call).toHaveBeenLastCalledWith("detach", { key: snapshot.key })
  expect(document.querySelector(".agent-chat")).toBeNull()
  off?.()
})

test("paired sessions keep the original explicit resume command, without local history access", async () => {
  const off = await history(true)
  call.mockResolvedValueOnce(snapshot)
  button(saved.title).click()
  await flush()
  expect(operations()).toEqual(["paired-info", "paired", "paired", "paired"])
  expect(call).toHaveBeenLastCalledWith("paired", {
    id: "peer",
    op: "open",
    args: { backend, target: { kind: "resume", sessionId: saved.id, cwd: saved.cwd } },
  })
  off?.()
})
