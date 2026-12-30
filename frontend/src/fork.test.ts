// @vitest-environment jsdom
import { beforeEach, expect, test, vi } from "vitest"
import type { ChatEvent } from "./api"
import { Chat } from "./chat"
import { SessionList } from "./sessions"

const api = vi.hoisted(() => ({
  watch: vi.fn(),
  inbox: vi.fn(async () => ({ items: [] })),
  onChat: vi.fn(),
  sessions: vi.fn(),
  loadSessionSeen: async () => ({ scope: "", baseline: null, seen: {} }),
  fork: vi.fn(),
  forkPrompt: vi.fn(),
  previewAttachment: vi.fn(),
  send: vi.fn(),
  canDelete: vi.fn(),
}))
vi.mock("./api", () => ({
  api,
  rpc: async () => null,
  subscribe: (_: string, __: unknown, next: (event: unknown) => void) => {
    queueMicrotask(() => next({ type: "ready" }))
    return vi.fn()
  },
}))

let emit: (e: ChatEvent) => void
let chat: Chat
const reply = { seq: 3, role: "assistant", text: "Done" }

beforeEach(() => {
  vi.resetAllMocks()
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
    },
  )
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.remove()
  }
  api.onChat.mockImplementation(fn => {
    emit = fn
  })
  chat = new Chat(vi.fn(), vi.fn(), vi.fn())
  chat.bindConnection(Promise.resolve("owner"))
  const notice = document.createElement("div")
  notice.id = "notice"
  document.body.replaceChildren(notice, chat.root)
  chat.open("source")
})

test("the live branch action appears only after the qualifying end and keeps drafts on the source", async () => {
  emit({ sessionId: "source", type: "append", message: reply })
  expect(chat.root.querySelector(".fork")).toBeNull()
  emit({ sessionId: "source", type: "status", running: false, message: { ...reply, forkSeq: 5 } })
  const branch = chat.root.querySelector<HTMLButtonElement>(".fork")!
  api.fork.mockRejectedValueOnce(new Error("session/fork-unavailable"))
  const input = chat.root.querySelector("textarea")!
  input.value = "draft"
  input.dispatchEvent(new Event("input"))
  branch.click()
  await vi.waitFor(() => expect(chat.root.textContent).toContain("session/fork-unavailable"))
  expect(api.fork).toHaveBeenCalledExactlyOnceWith("source", 5)
  expect(chat.sessionID).toBe("source")
  expect(input.value).toBe("draft")
  api.fork.mockResolvedValueOnce({ sessionId: "child", queueStateUnknown: true })
  branch.click()
  await vi.waitFor(() => expect(chat.sessionID).toBe("child"))
  expect(document.querySelector("dialog")?.textContent).toContain("未能读取分支的队列")
  expect(input.value).toBe("")
  chat.open("source")
  expect(input.value).toBe("draft")
})

test("late completions from a replaced snapshot cannot hijack the next session", async () => {
  emit({ sessionId: "source", type: "snapshot", messages: [{ ...reply, forkSeq: 5 }] })
  api.fork.mockResolvedValueOnce({ sessionId: "child" })
  chat.root.querySelector<HTMLButtonElement>(".fork")!.click()
  chat.open("another")
  await Promise.resolve()
  expect(chat.sessionID).toBe("another")
})

test("the session menu delegates the latest completed turn to DSH and excludes subagents", async () => {
  const open = vi.fn()
  const sessions = new SessionList(open, vi.fn(), vi.fn())
  document.body.append(sessions.root)
  api.sessions.mockResolvedValue([
    { sessionId: "source", title: "Source" },
    { sessionId: "child", title: "Child", origin: "subagent" },
  ])
  sessions.reset(true)
  await vi.waitFor(() => expect(sessions.root.querySelectorAll(".session-row")).toHaveLength(2))
  sessions.root.querySelector<HTMLButtonElement>("[aria-label='管理对话 · Child']")!.click()
  expect(document.querySelector("dialog")?.textContent).not.toContain("分叉对话")
  document.querySelector("dialog")!.close()
  sessions.root.querySelector<HTMLButtonElement>("[aria-label='管理对话 · Source']")!.click()
  api.fork.mockResolvedValueOnce({ sessionId: "branch" })
  const fork = [...document.querySelectorAll<HTMLButtonElement>("dialog button")].find(
    b => b.textContent === "分叉对话",
  )!
  fork.click()
  await vi.waitFor(() => expect(open).toHaveBeenCalledWith("branch"))
  expect(api.fork).toHaveBeenCalledExactlyOnceWith("source", null)
})

const question = { seq: 2, role: "user", text: "Original question" }
const answer = { ...reply, forkSeq: 5 }
const idle = { supported: true, scope: "current", items: [] }
const image = { kind: "image", attachmentId: "visible" }
function snapshot(fields: Partial<ChatEvent> = {}) {
  emit({ sessionId: "source", type: "snapshot", messages: [question, answer], scope: "current", ...fields })
}
const regeneration = () => chat.root.querySelector<HTMLButtonElement>(".regenerate")
const edit = () => chat.root.querySelector<HTMLButtonElement>(".edit-prompt")

test("editing puts the visible text in a new draft, without resending or replacing the source draft", async () => {
  api.forkPrompt.mockResolvedValue({ sessionId: "edited", leftQueued: 0 })
  snapshot({
    messages: [{ ...question, text: "<dsh-note>persona</dsh-note>\nHello", attachments: [image] }, answer],
  })
  const input = chat.root.querySelector("textarea")!
  input.value = "private draft"
  input.dispatchEvent(new Event("input"))
  expect(chat.root.textContent).not.toContain("persona")
  edit()!.click()
  await vi.waitFor(() => expect(chat.sessionID).toBe("edited"))
  expect(api.forkPrompt).toHaveBeenCalledExactlyOnceWith("source", "current", 2, true)
  expect(api.send).not.toHaveBeenCalled()
  expect(input.value).toBe("Hello")
  expect(chat.root.textContent).toContain("请重新添加")
  chat.open("source")
  expect(input.value).toBe("private draft")
})

test("regenerate reads images in order before forking and reuses the receipt if sending fails", async () => {
  api.inbox.mockResolvedValue(idle)
  const images = [
    { name: "a.png", data: "AA", mediaType: "image/png" },
    { name: "b.png", data: "BB", mediaType: "image/png" },
  ]
  api.previewAttachment.mockResolvedValueOnce(images[0]).mockResolvedValueOnce(images[1])
  api.forkPrompt.mockResolvedValue({ sessionId: "retry", leftQueued: 0 })
  api.send.mockRejectedValueOnce(new Error("connection lost"))
  snapshot({ messages: [{ ...question, attachments: [image, image] }, answer] })
  await vi.waitFor(() => expect(regeneration()).toBeTruthy())
  regeneration()!.click()
  await vi.waitFor(() => expect(api.send).toHaveBeenCalledTimes(1))
  expect(api.previewAttachment.mock.calls).toEqual([
    ["source", "current", 2, 0],
    ["source", "current", 2, 1],
  ])
  expect(api.previewAttachment.mock.invocationCallOrder[1]).toBeLessThan(
    api.forkPrompt.mock.invocationCallOrder[0],
  )
  expect(api.send).toHaveBeenCalledWith("retry", question.text, expect.any(String), images)
  expect(api.forkPrompt).toHaveBeenCalledExactlyOnceWith("source", "current", 2, false)
  chat.root.querySelector("form")!.requestSubmit()
  await vi.waitFor(() => expect(api.send).toHaveBeenCalledTimes(2))
  expect(api.send.mock.calls[0]).toEqual(api.send.mock.calls[1])
})

test("unconfirmed branch queue keeps regeneration in the composer", async () => {
  api.inbox.mockResolvedValue(idle)
  api.forkPrompt.mockResolvedValueOnce({ sessionId: "unconfirmed", leftQueued: 1 })
  snapshot()
  await vi.waitFor(() => expect(regeneration()).toBeTruthy())
  regeneration()!.click()
  await vi.waitFor(() => expect(chat.sessionID).toBe("unconfirmed"))
  expect(api.send).not.toHaveBeenCalled()
  expect(chat.root.querySelector("textarea")!.value).toBe(question.text)
  expect(document.querySelector("dialog")?.textContent).toContain("继承的排队消息")
})

test("regeneration needs the latest, finished, idle, reproducible turn", async () => {
  api.inbox.mockResolvedValue(idle)
  const file = { kind: "file", attachmentId: "a" }
  for (const state of [
    { running: true },
    { subagent: true },
    { messages: [question, reply] },
    { messages: [question, answer, question] },
    { messages: [{ ...question, attachments: [file] }, answer] },
    { messages: [{ ...question, text: "password=" + "redacted".repeat(2) }, answer] },
  ]) {
    snapshot(state)
    await Promise.resolve()
    expect(regeneration()).toBeNull()
    if (state.subagent) expect(edit()).toBeNull()
  }
  api.inbox.mockResolvedValueOnce({ ...idle, items: [{ id: "queued", text: "next" }] as never[] })
  snapshot()
  await Promise.resolve()
  expect(regeneration()).toBeNull()
  emit({ sessionId: "source", type: "inbox" })
  await vi.waitFor(() => expect(regeneration()).toBeTruthy())
  emit({ sessionId: "source", type: "status", running: true })
  expect(regeneration()).toBeNull()
})

test("disconnect during image preparation or after a fork cannot send or change the active session", async () => {
  api.inbox.mockResolvedValue(idle)
  api.previewAttachment.mockResolvedValueOnce({})
  api.forkPrompt.mockResolvedValue({ sessionId: "late", leftQueued: 0 })
  snapshot({ messages: [{ ...question, attachments: [image] }, answer] })
  await vi.waitFor(() => expect(regeneration()).toBeTruthy())
  regeneration()!.click()
  emit({ sessionId: "source", type: "reset" })
  await Promise.resolve()
  expect(api.forkPrompt).not.toHaveBeenCalled()
  snapshot()
  edit()!.click()
  emit({ sessionId: "source", type: "disconnected" })
  await Promise.resolve()
  expect(api.forkPrompt).toHaveBeenCalledOnce()
  expect(api.send).not.toHaveBeenCalled()
  expect(chat.sessionID).toBe("source")
})
