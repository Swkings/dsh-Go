// @vitest-environment jsdom
import { afterEach, beforeAll, expect, it, vi } from "vitest"
import { traceOf } from "./turnTrace"
import { ChatHistory } from "./chatHistory"
import type { ChatEvent, Message } from "./api"
import type { TurnMark } from "../bindings/github.com/Swkings/dsh-Go/internal/dsh/models"

const api = vi.hoisted(() => ({ history: vi.fn() }))
vi.mock("./api", () => ({ api }))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({}))

// Milliseconds relative to the start of follow_approval_with_resync.jsonl.
// Keep the same fixture expectations as dsh_client/test/trace_test.dart.
const marks: TurnMark[] = [
  { seq: 6, time: 61, kind: "step/start", step: 1 },
  { seq: 8, time: 63, kind: "user/message" },
  { seq: 9, time: 64, kind: "user/message" },
  { seq: 10, time: 64, kind: "user/message" },
  {
    seq: 18,
    time: 1599,
    kind: "assistant/message",
    step: 1,
    first: 703,
    usage: { input: 3775, read: 6400, write: 0, output: 209, reasoning: 95 },
  },
  { seq: 19, time: 1601, kind: "tool/call", call: "a" },
  { seq: 20, time: 1607, kind: "approval/asked", call: "a", approval: "b" },
  { seq: 21, time: 1611, kind: "approval/decided", approval: "b" },
  { seq: 22, time: 1697, kind: "tool/result", call: "a" },
  { seq: 23, time: 1698, kind: "step/end" },
  { seq: 24, time: 1706, kind: "step/start", step: 2 },
  {
    seq: 26,
    time: 2080,
    kind: "assistant/message",
    step: 2,
    first: 2079,
    usage: { input: 158, read: 10240, write: 0, output: 2, reasoning: 0 },
  },
  { seq: 27, time: 2080, kind: "step/end" },
]

it("separates wait and tool time and excludes cached input and reasoning from double counting", () => {
  const trace = traceOf(marks, 0, 2081)
  expect(trace).toMatchObject({
    model: 1912,
    waiting: 4,
    tools: 86,
    duration: 2081,
    steps: 2,
    total: 20784,
    usage: { input: 3933, read: 16640, output: 211, reasoning: 95 },
  })
  expect(trace.speed).toBeCloseTo(211 / 0.897)
  expect(trace.spans.map(s => [s.kind, s.duration])).toEqual([
    ["model", 1538],
    ["approval", 4],
    ["tool", 86],
    ["model", 374],
  ])
})

it("combines first output across attempts, counts only committed steps, and skips unavailable rates", () => {
  const trace = traceOf(
    [
      { seq: 1, time: 10, kind: "step/start", step: 1 },
      { seq: 2, time: 50, kind: "assistant/attempt", step: 1, first: 16 },
      { seq: 3, time: 50, kind: "llm/retry", step: 1 },
      { ...marks[4], time: 180, first: 127 },
      { seq: 19, time: 192, kind: "step/start", step: 2 },
    ],
    0,
    210,
  )
  expect(trace.steps).toBe(1)
  expect(trace.speed).toBeUndefined()
  expect(trace.spans[0]).toMatchObject({ first: 16, retries: 1 })
  expect(trace.spans[1]).toMatchObject({ interrupted: true, duration: 18 })
})

it("times parallel tools and questions independently and does not count an unanswered approval as execution", () => {
  const trace = traceOf(
    [
      { seq: 1, time: 50, kind: "tool/call", call: "a" },
      { seq: 2, time: 51, kind: "tool/call", call: "b", question: true },
      { seq: 3, time: 52, kind: "tool/call", call: "c" },
      { seq: 4, time: 60, kind: "approval/asked", call: "c", approval: "hold" },
      { seq: 5, time: 200, kind: "tool/result", call: "a", failed: true },
    ],
    0,
    250,
  )
  expect(trace).toMatchObject({ waiting: 389, tools: 150 })
  expect(trace.spans.map(s => s.kind)).toEqual(["tool", "question", "approval"])
  expect(trace.spans[0].failed).toBe(true)
  expect(trace.spans[2].interrupted).toBe(true)
  expect(trace.total).toBeUndefined()
})

it("keeps a call cancelled during approval out of tool execution time", () => {
  const trace = traceOf(
    [
      { seq: 1, time: 10, kind: "tool/call", call: "x" },
      { seq: 2, time: 20, kind: "approval/asked", call: "x", approval: "a" },
      { seq: 3, time: 120, kind: "tool/result", call: "x", failed: true },
    ],
    0,
    140,
  )
  expect(trace).toMatchObject({ waiting: 100, tools: 0, spans: [{ kind: "approval", interrupted: true }] })
})

beforeAll(() => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
})
afterEach(() => document.body.replaceChildren())
const start = { start: true, completed: false, turn: 1, seq: 4, time: 1000 }
const end = { start: false, completed: true, turn: 1, seq: 28, time: 3081, reason: "completed" }
const messages: Message[] = [
  { seq: 19, role: "tool", text: "private command", toolStart: true },
  { seq: 26, role: "assistant", text: "private message" },
]
const captured = marks.map(m => ({ ...m, time: m.time + 1000, first: m.first && m.first + 1000 }))
const base: ChatEvent = {
  sessionId: "s",
  scope: "scope",
  type: "snapshot",
  messages,
  turns: [start, end],
  marks: captured,
  beforeSeq: 4,
  cursor: 28,
}
function snapshot(extra: Partial<ChatEvent>) {
  const h = new ChatHistory(document.createElement("div"), document.createElement("button"), vi.fn(), vi.fn())
  document.body.append(h.root)
  h.clear("s")
  h.snapshot({ ...base, ...extra })
  return h
}
const notes = () => [...document.querySelectorAll<HTMLButtonElement>(".turn-footnote")]
it("recovers one footnote from a partial page and keeps statistics out of exports", async () => {
  const h = snapshot({
    turns: [end],
    hasMore: true,
    messages: [messages[1]],
    beforeSeq: 21,
    marks: captured.slice(7),
  })
  expect(notes()).toHaveLength(0)
  api.history.mockResolvedValueOnce({
    beforeSeq: 4,
    hasMore: false,
    turns: [start],
    marks: captured.slice(0, 7),
    messages: [messages[0]],
  })
  h.root.querySelector<HTMLButtonElement>(".older")!.click()
  await vi.waitFor(() => expect(notes()).toHaveLength(1))
  h.snapshot({
    ...base,
    turns: [end],
    hasMore: true,
    beforeSeq: 21,
    marks: captured.slice(7),
    messages: [messages[1]],
  })
  expect(notes()).toHaveLength(1)
  expect(h.messages).toEqual(messages)
  const [note] = notes()
  expect(note.textContent).toBe("2.1 秒 · 2 步 · 20.8K tokens · 235 tokens/秒")
  note.click()
  const dialog = document.querySelector<HTMLDialogElement>(".turn-trace")!
  expect(dialog.open).toBe(true)
  expect(dialog.textContent).not.toContain("private")
  expect(dialog.querySelector(".turn-breakdown dd:last-child")?.textContent).toBe("211其中推理 95")
  expect(dialog.querySelectorAll("li")).toHaveLength(4)
  h.suspend()
  expect(dialog.open).toBe(false)
})

it("ignores old scopes, shows stopped traces without folding, and refreshes across snapshots", () => {
  const h = snapshot({ turns: [start], running: true, marks: captured.slice(0, 7) })
  const event: ChatEvent = {
    type: "status",
    sessionId: "s",
    turns: [{ ...end, completed: false, reason: "aborted" }],
    scope: "scope",
    marks: captured.slice(7),
  }
  h.turnStatus({ ...event, scope: "stale" })
  expect(notes()).toHaveLength(0)
  h.turnStatus(event)
  expect(notes()[0].getAttribute("aria-label")).toContain("已停止")
  expect(document.querySelector(".turn-process")).toBeNull()
  h.snapshot({ ...base, marks: [], turns: [start, { ...end, time: undefined }] })
  expect(notes()).toHaveLength(0)
})
