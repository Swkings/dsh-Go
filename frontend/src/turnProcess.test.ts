// @vitest-environment jsdom
import { afterEach, expect, it, vi } from "vitest"
import fixture from "../../app/test/plugins/view/fixtures/live_tool_card.jsonl?raw"
import type { Message, ChatEvent } from "./api"
import { ChatHistory } from "./chatHistory"
import { turnProcessSwitch } from "./turnProcess"
import { applyLanguage } from "./i18n"

const api = vi.hoisted(() => ({ history: vi.fn() }))
vi.mock("./api", () => ({ api }))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({}))

afterEach(async () => {
  vi.restoreAllMocks()
  document.body.replaceChildren()
  localStorage.clear()
  await applyLanguage("zh")
})

const start = { seq: 1, start: true, completed: false, turn: 1 }
const end = { seq: 9, start: false, completed: true, turn: 1 }
const reply = (seq: number, extra: Partial<Message> = {}): Message => ({
  role: "assistant",
  seq,
  text: "reply " + seq,
  ...extra,
})
const call = reply(3, { role: "tool", toolStart: true, text: "fetch" })
const result = reply(4, { role: "tool" })
const snapshot: ChatEvent = {
  type: "snapshot",
  sessionId: "main",
  scope: "scope",
  cursor: 9,
  beforeSeq: 1,
  turns: [start, end],
  messages: [reply(2), call, result, reply(6)],
}
function history(extra: Partial<ChatEvent> = {}) {
  const h = new ChatHistory(document.createElement("div"), document.createElement("button"), vi.fn(), vi.fn())
  document.body.append(h.root)
  h.clear("main")
  h.snapshot({ ...snapshot, ...extra })
  return h
}
const toggles = () => [...document.querySelectorAll<HTMLButtonElement>(".turn-process")]
const row = (seq: number) => document.querySelector<HTMLElement>('[data-seq="' + seq + '"]')!
const hidden = (seq: number) => row(seq).classList.contains("turn-hidden")

it("keeps every explicit answer, separates reasoning and preserves live tool cards and detail state", async () => {
  const toolView = fixture
    .trim()
    .split("\n")
    .map(l => JSON.parse(l))
    .find(e => e.type === "tool/result").data.meta["dsh-go/view"]
  const messages = [
    reply(2, { finalAnswer: true, reasoning: "consider" }),
    call,
    { ...result, toolView },
    reply(5),
    reply(6, { finalAnswer: true }),
    reply(7),
  ]
  const h = history({ messages })
  expect(h.messages).toEqual(messages)
  expect([2, 3, 4, 5, 6, 7].map(hidden)).toEqual([false, true, false, true, false, true])
  expect(row(2).querySelector("details.turn-hidden")).toBeTruthy()
  expect(row(4).querySelector(".dsh-plugin-view")?.textContent).toContain("东京 · 今天")
  expect(row(4).querySelector("details.turn-hidden")).toBeTruthy()
  const [toggle] = toggles()
  expect(toggle.textContent).toBe("已完成 · 1 次工具调用 · 2 条消息")
  expect(toggle.getAttribute("aria-expanded")).toBe("false")
  toggle.click()
  expect(document.querySelector(".turn-hidden")).toBeNull()
  row(4).querySelector("details")!.open = true
  toggle.click()
  toggle.click()
  await applyLanguage("en")
  h.relabel()
  expect(toggles()[0].textContent).toContain("Tool calls")
  expect(toggles()[0].getAttribute("aria-expanded")).toBe("true")
  expect(row(4).querySelector("details")!.open).toBe(true)
  h.clear("new")
  h.snapshot({ ...snapshot, sessionId: "new" })
  expect(hidden(2)).toBe(true)
})

it("keeps the last reply per user interruption only when no later tool follows", () => {
  history({
    messages: [reply(2), call, result, reply(5, { role: "user" }), reply(6), reply(7, { reasoning: "think" })],
  })
  expect([2, 3, 4, 5, 6, 7].map(hidden)).toEqual([true, true, true, false, true, false])
  expect(toggles()).toHaveLength(2)
  toggles()[0].click()
  expect([2, 3, 4, 5, 6, 7].map(hidden)).toEqual([false, false, false, false, true, false])
  expect(row(7).querySelector("details.turn-hidden")).toBeTruthy()
})

it("does not add a second toggle around one reasoning block", () => {
  const h = history({ messages: [reply(2, { reasoning: "consider" })] })
  expect(toggles()).toHaveLength(0)
  h.snapshot({
    ...snapshot,
    messages: [reply(2, { reasoning: "first", text: "" }), reply(3, { reasoning: "again" })],
  })
  expect(toggles()[0].textContent).toContain("2 段思考")
  expect(hidden(3)).toBe(false)
})

it("requires an actual completed matching turn and rejects late status from a different scope", () => {
  const h = history({ turns: [end] })
  for (const turns of [
    [end],
    [start, { ...end, completed: false }],
    [start, { ...end, turn: 2 }],
    [
      { ...start, turn: 0 },
      { ...end, turn: 0 },
    ],
    [start],
  ]) {
    h.snapshot({ ...snapshot, turns })
    expect(toggles()).toHaveLength(0)
  }
  h.turnStatus({ type: "status", sessionId: "main", scope: "previous", turns: [end] })
  expect(toggles()).toHaveLength(0)
  h.turnStatus({ type: "status", sessionId: "main", scope: "scope", turns: [end] })
  expect(toggles()).toHaveLength(1)
  expect(hidden(6)).toBe(false)
})

it("joins older and newer edges exactly once after a partial page and an overlapping snapshot", async () => {
  const h = history({ beforeSeq: 4, hasMore: true, messages: [result, reply(6)], turns: [end] })
  expect(toggles()).toHaveLength(0)
  api.history.mockResolvedValueOnce({ messages: [reply(2), call], beforeSeq: 1, hasMore: false, turns: [start] })
  h.root.querySelector<HTMLButtonElement>(".older")!.click()
  await vi.waitFor(() => expect(toggles()).toHaveLength(1))
  h.snapshot({ ...snapshot, beforeSeq: 6, hasMore: true, messages: [reply(6)], turns: [end] })
  expect(toggles()).toHaveLength(1)
  expect([2, 3, 4, 6].map(hidden)).toEqual([true, true, true, false])
  expect(h.messages).toEqual(snapshot.messages)
})

it("applies the preference immediately only after readback, including to the next snapshot", () => {
  const h = history()
  const dialog = document.createElement("dialog")
  const toggle = turnProcessSwitch(dialog)
  expect(toggle.getAttribute("aria-checked")).toBe("true")
  vi.spyOn(Storage.prototype, "setItem").mockImplementationOnce(() => {})
  toggle.click()
  expect(dialog.querySelector('[role="alert"]')).toBeTruthy()
  expect(hidden(3)).toBe(true)
  toggle.click()
  expect(dialog.querySelector('[role="alert"]')).toBeNull()
  expect(hidden(3)).toBe(false)
  expect(toggles()).toHaveLength(0)
  h.snapshot(snapshot)
  expect(toggles()).toHaveLength(0)
  toggle.click()
  expect(toggles()).toHaveLength(1)
})

it("excludes hidden reasoning from process counts and never folds the last remaining answer", () => {
  const messages = [
    reply(2, { text: "", reasoning: "before" }),
    reply(3, { reasoning: "with answer" }),
    reply(4, { text: "", reasoning: "after" }),
  ]
  const h = history({ messages })
  expect(toggles()).toHaveLength(1)
  for (const detail of h.root.querySelectorAll<HTMLDetailsElement>("article > details")) detail.hidden = true
  h.root.dispatchEvent(new Event("turn-preference"))
  expect(toggles()).toHaveLength(0)
  expect(hidden(3)).toBe(false)
  expect(row(3).textContent).toContain("reply 3")
  for (const detail of h.root.querySelectorAll<HTMLDetailsElement>("article > details")) detail.hidden = false
  h.root.dispatchEvent(new Event("turn-preference"))
  expect(toggles()).toHaveLength(1)
})
