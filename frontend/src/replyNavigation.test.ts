// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import type { ChatEvent, Message } from "./api"
import { Chat } from "./chat"
import { ReplyIndex } from "./replyIndex"

const api = vi.hoisted(() => ({
  onChat: vi.fn(),
  watch: vi.fn(),
  unwatch: vi.fn(),
  inbox: vi.fn(async () => ({ items: [] })),
  history: vi.fn(),
  send: vi.fn(),
  forkPrompt: vi.fn(),
}))
vi.mock("./api", () => ({ api, subscribe: () => vi.fn(), rpc: async () => null }))

let chat: Chat
let emit: (event: ChatEvent) => void
const originalScroll = HTMLElement.prototype.scrollIntoView
const scrolled = vi.fn()
const available = new Set(["source", "child"])
const fork = { parentSessionId: "source", parentPromptSeq: 23, childSessionId: "child", childPromptSeq: 24 }
const index = new ReplyIndex({ forks: [fork] })
const ask = (seq: number): Message => ({ seq, role: "user", text: "question " + seq })
const reply = (seq: number): Message => ({ seq, role: "assistant", text: "answer " + seq, forkSeq: seq + 1 })
const target = () => [ask(24), reply(30)]
const newest = () => [ask(84), reply(88)]
const older = () => chat.root.querySelector<HTMLButtonElement>(".older")
const nav = (seq: number) =>
  chat.root.querySelectorAll<HTMLButtonElement>('.message[data-seq="' + seq + '"] .reply-versions button')

beforeEach(() => {
  vi.resetAllMocks()
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
    },
  )
  HTMLElement.prototype.scrollIntoView = function (options) {
    scrolled(this.dataset.seq, options)
  }
  api.onChat.mockImplementation(fn => (emit = fn))
  chat = new Chat(vi.fn(), vi.fn(), vi.fn())
  chat.bindConnection(Promise.resolve("owner"))
  document.body.replaceChildren(chat.root)
  chat.open("source")
  snapshot([ask(23), reply(28)])
  chat.setReplyIndex(index, available)
})

afterEach(() => {
  HTMLElement.prototype.scrollIntoView = originalScroll
  vi.unstubAllGlobals()
  document.body.replaceChildren()
  expect(api.send).not.toHaveBeenCalled()
  expect(api.forkPrompt).not.toHaveBeenCalled()
})

function snapshot(messages: Message[], beforeSeq = 0) {
  const sessionId = chat.sessionID
  emit({ type: "reset", sessionId })
  emit({
    type: "snapshot",
    sessionId,
    scope: sessionId + "-scope",
    messages,
    beforeSeq,
    hasMore: beforeSeq > 0,
    cursor: messages.at(-1)!.seq + 1,
  })
}

async function next(seq = 28) {
  nav(seq)[1].click()
  await vi.waitFor(() => expect(api.watch).toHaveBeenCalledWith("child", -1, "owner"))
  expect(chat.sessionID).toBe("child")
}

async function centered(seq: number) {
  await vi.waitFor(() =>
    expect(scrolled).toHaveBeenCalledExactlyOnceWith(String(seq), expect.objectContaining({ block: "center" })),
  )
}

it("opens a completed version at its own answer, then navigates back without losing drafts", async () => {
  const input = chat.root.querySelector("textarea")!
  input.value = "unsent text"
  input.dispatchEvent(new Event("input"))
  await next()
  snapshot([...target(), ...newest()])
  await centered(30)
  expect(input.value).toBe("")
  scrolled.mockClear()
  nav(30)[0].click()
  expect(chat.sessionID).toBe("source")
  snapshot([ask(23), reply(28)])
  await centered(28)
  expect(input.value).toBe("unsent text")
  expect(api.history).not.toHaveBeenCalled()
})

it("edits use the question anchor even when a completed answer follows", async () => {
  chat.setReplyIndex(new ReplyIndex({ forks: [{ ...fork, edited: true }] }), available)
  expect(nav(28)).toHaveLength(0)
  await next(23)
  snapshot(target())
  await centered(24)
  expect(nav(24)).toHaveLength(2)
})

it("falls back to the question when the other version has no completed answer", async () => {
  await next()
  snapshot([ask(24), { role: "system", seq: 26, text: "turn/error" }, ...newest()])
  await centered(24)
})

it("follows successive history cursors to a prompt split from its answer, then stops", async () => {
  api.history
    .mockResolvedValueOnce({ messages: [], beforeSeq: 64, hasMore: true })
    .mockResolvedValueOnce({ messages: [reply(30), ask(52), reply(61)], beforeSeq: 29, hasMore: true })
    .mockResolvedValueOnce({ messages: [ask(24)], beforeSeq: 18, hasMore: true })
  await next()
  snapshot(newest(), 72)
  await centered(30)
  expect(api.history.mock.calls).toEqual([
    ["child", 72],
    ["child", 64],
    ["child", 29],
  ])
  expect(nav(30)).toHaveLength(2)
  expect(older()?.disabled).toBe(false)
})

it.each(["switch", "reset", "reconnect"])("drops an in-flight page after %s", async action => {
  let finish!: (value: unknown) => void
  api.history.mockReturnValueOnce(new Promise(resolve => (finish = resolve)))
  await next()
  snapshot(newest(), 72)
  await vi.waitFor(() => expect(api.history).toHaveBeenCalledExactlyOnceWith("child", 72))
  if (action === "switch") chat.open("other")
  if (action === "reset") {
    chat.reset()
    chat.open("child")
  }
  if (action === "reconnect") emit({ type: "reset", sessionId: "child" })
  else snapshot([ask(90), reply(97)])
  finish({ messages: [ask(52), reply(61)], beforeSeq: 42, hasMore: true })
  await new Promise(resolve => setTimeout(resolve, 0))
  expect(chat.sessionID).toBe(action === "switch" ? "other" : "child")
  expect(chat.root.querySelectorAll(".history .message")).toHaveLength(2)
  expect(chat.root.querySelector('[data-seq="52"]')).toBeNull()
  if (action === "reconnect") snapshot([ask(90), reply(97)])
  expect(older()).toBeNull()
  expect(api.history).toHaveBeenCalledOnce()
  expect(scrolled).not.toHaveBeenCalled()
})

it("leaves the failed cursor available for a manual retry without replaying the switch", async () => {
  api.history
    .mockRejectedValueOnce(new Error("session/page unavailable"))
    .mockResolvedValueOnce({ messages: target(), beforeSeq: 0, hasMore: false })
  await next()
  snapshot(newest(), 72)
  await vi.waitFor(() => {
    expect(api.history).toHaveBeenCalledOnce()
    expect(older()?.disabled).toBe(false)
  })
  expect(scrolled).not.toHaveBeenCalled()
  older()!.click()
  await vi.waitFor(() => expect(nav(30)).toHaveLength(2))
  expect(api.history.mock.calls).toEqual([
    ["child", 72],
    ["child", 72],
  ])
  expect(older()).toBeNull()
})

it("drops a stale arrow when the host no longer lists its destination", async () => {
  const old = nav(28)[1]
  chat.setReplyIndex(index, new Set(["source"]))
  expect(nav(28)).toHaveLength(0)
  old.click()
  await Promise.resolve()
  expect(chat.sessionID).toBe("source")
  expect(api.watch).not.toHaveBeenCalledWith("child", -1, "owner")
  expect(scrolled).not.toHaveBeenCalled()
})
