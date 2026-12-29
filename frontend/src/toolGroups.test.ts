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

const card = fixture
  .trim()
  .split("\n")
  .map(line => JSON.parse(line))
  .find(e => e.type === "tool/result").data.meta["dsh-go/view"]
const call = (seq: number, text = "read"): Message => ({
  role: "tool",
  text,
  toolStart: true,
  seq,
  toolCallId: "c" + seq,
})
const result = (start: number, seq = start + 1, data?: Partial<Message>): Message => ({
  role: "tool",
  text: "details " + seq,
  seq,
  toolCallId: "c" + start,
  ...data,
})
const batch = (first: number, count = 3) =>
  Array.from({ length: count }, (_, i) => first + i * 2).flatMap(seq => [call(seq), result(seq)])
const start = { seq: 1, start: true, completed: false, turn: 1 }
const end = { seq: 21, start: false, completed: true, turn: 1 }
const event = { sessionId: "s", scope: "scope" }
function setup(messages: Message[], options: Partial<ChatEvent> = {}) {
  const scroll = document.createElement("div")
  const history = new ChatHistory(scroll, document.createElement("button"), vi.fn(), vi.fn())
  document.body.append(scroll)
  scroll.append(history.root)
  history.clear("s")
  history.snapshot({ ...event, type: "snapshot", messages, ...options })
  return { history, scroll }
}
const row = (seq: number) => document.querySelector<HTMLElement>('[data-seq="' + seq + '"]')!
const groups = () => Array.from(document.querySelectorAll<HTMLButtonElement>(".tool-group"))
const hidden = (seq: number) => !!row(seq).querySelector("details")?.closest(".tool-hidden,.turn-hidden")
const expanded = (node: HTMLElement) => node.getAttribute("aria-expanded") === "true"

it("counts calls once despite parallel, reordered results and does not leak output in the summary", () => {
  const messages = [
    ...batch(2, 2),
    { role: "assistant", seq: 6, text: "step" },
    call(7),
    call(8),
    call(9),
    result(9, 10, { toolFailed: true, text: "private failure" }),
    result(7, 11, { toolFailed: true, text: "no sandbox backend is usable" }),
    result(8, 12),
  ]
  const { history } = setup(messages)
  expect(history.messages).toEqual(messages)
  expect(groups()).toHaveLength(1)
  expect(groups()[0].textContent).toMatch(/^3 次工具调用\s*失败 1$/)
  expect([2, 3, 4, 5].some(hidden)).toBe(false)
  expect([7, 8, 9, 10, 11, 12].every(hidden)).toBe(true)
  const details = row(10).querySelector("details")!
  groups()[0].click()
  details.open = true
  groups()[0].click()
  groups()[0].click()
  expect(details.open && details.isConnected && !hidden(10)).toBe(true)
})

it("retains only the trailing live batch, including unsettled calls, without scanning history on append", () => {
  const { history } = setup(batch(2, 2), { running: true, turns: [start] })
  history.append(call(6))
  const toggle = groups()[0]
  expect([2, 4, 6].map(hidden)).toEqual([true, true, false])
  toggle.focus()
  const scans = vi.spyOn(history.root, "querySelectorAll")
  history.append(call(7))
  history.append(result(7, 8))
  expect([6, 7, 8].some(hidden)).toBe(false)
  history.append(call(9))
  expect([6, 7, 8, 9].map(hidden)).toEqual([false, true, true, false])
  history.append(result(6, 10))
  history.append(result(9, 11))
  expect([6, 9, 10, 11].some(hidden)).toBe(false)
  expect(groups()[0]).toBe(toggle)
  expect(document.activeElement).toBe(toggle)
  expect(toggle.textContent).toBe("5 次工具调用")
  expect(scans).not.toHaveBeenCalled()
  history.streamThinking("a")
  history.streamThinking("ab")
  expect([6, 9, 10, 11].every(hidden)).toBe(true)
})

it("shows a single outer summary first, retains both toggles and does not couple grouping to the preference", async () => {
  const { history } = setup(batch(2), { running: true, turns: [start] })
  const inner = groups()[0]
  const body = row(5)
  const status = { ...event, type: "status" as const, turns: [end], running: false }
  history.turnStatus({ ...status, scope: "stale" })
  expect(hidden(7)).toBe(false)
  history.turnStatus(status)
  const outer = history.root.querySelector<HTMLButtonElement>(".turn-process")!
  expect(inner.closest(".turn-hidden")).toBeTruthy()
  expect(outer.textContent).toBe("已完成 · 3 次工具调用")
  outer.click()
  expect(hidden(5)).toBe(true)
  expect(inner.closest(".turn-hidden")).toBeNull()
  inner.click()
  expect(hidden(5)).toBe(false)
  outer.click()
  const setting = turnProcessSwitch(document.createElement("dialog"))
  setting.click()
  expect(history.root.querySelector(".turn-process")).toBeNull()
  expect(expanded(inner)).toBe(true)
  expect(row(5)).toBe(body)
  expect(hidden(5)).toBe(false)
  inner.click()
  expect(hidden(5)).toBe(true)
  setting.click()
  expect(inner.closest(".turn-hidden")).toBeTruthy()
  const center = vi.fn()
  body.scrollIntoView = center
  await history.reveal({ sessionId: "s", promptSeq: 5, afterReply: false })
  expect(center).toHaveBeenCalledWith({ block: "center" })
  expect(hidden(5)).toBe(false)
})

it("splits at a late tool card without replacing the card, surrounding logs or attachments", () => {
  const { history } = setup([...batch(2), call(8)], { running: true, toolActive: true })
  expect(groups()[0].textContent).toBe("4 次工具调用")
  const first = row(2)
  history.append(result(8, 9, { toolView: card }))
  const view = row(9).querySelector(".dsh-plugin-view")!
  for (const message of [
    ...batch(10),
    call(16),
    result(16, 17, { attachments: [{ kind: "image", attachmentId: "asset" }] }),
  ])
    history.append(message)
  expect(groups().map(button => button.textContent)).toEqual(["3 次工具调用", "3 次工具调用"])
  expect([8, 9, 16, 17].some(hidden)).toBe(false)
  expect(view.textContent).toContain("东京 · 今天")
  expect(view.closest(".tool-hidden")).toBeNull()
  expect(row(17).querySelector(".message-attachment")).toBeTruthy()
  for (const button of groups()) button.click()
  expect(view.isConnected && first.isConnected).toBe(true)
})

it("never joins different turns, interruptions, commands, peer exchanges or system notices", () => {
  const messages: Message[] = [
    ...batch(2, 2),
    ...batch(8, 2),
    { role: "user", seq: 12, text: "interrupt" },
    ...batch(13, 2),
    { role: "command", seq: 17, text: "/ping", commandId: "q" },
    ...batch(18, 2),
    call(22, "peers_wait"),
    result(22),
    ...batch(24, 2),
    { role: "system", seq: 28, text: "status" },
    ...batch(29, 2),
  ]
  setup(messages, { turns: [start, { ...end, seq: 6, completed: false }, { ...start, seq: 7, turn: 2 }] })
  expect(groups()).toHaveLength(0)
})

it("retains expansion across relabel and clears it across sessions", async () => {
  const { history } = setup(batch(2, 5))
  groups()[0].click()
  await applyLanguage("en")
  history.relabel()
  expect(groups()[0].textContent).toBe("Tool calls · 5")
  expect(expanded(groups()[0])).toBe(true)
  history.clear("another")
  history.snapshot({ ...event, sessionId: "another", type: "snapshot", messages: batch(2) })
  expect(expanded(groups()[0])).toBe(false)
})

it("keeps the most recent settled call in a running snapshot and closes it on interruption", () => {
  const { history } = setup([call(1), call(2), call(3), result(3, 4), result(1, 5), result(2, 6)], {
    running: true,
  })
  expect([1, 2, 3, 4, 5, 6].map(hidden)).toEqual([true, true, false, false, true, true])
  history.turnStatus({ ...event, type: "status", running: true })
  expect(hidden(3)).toBe(false)
  history.turnStatus({ ...event, type: "status", running: false })
  expect([1, 2, 3, 4, 5, 6].every(hidden)).toBe(true)
  expect(history.root.querySelector(".turn-process")).toBeNull()
  expect(groups()).toHaveLength(1)
})

it("matches results still in flight on both sides of a parallel card and does not group a page orphan", () => {
  const { history } = setup([result(0, 1), ...[2, 3, 4, 5, 6, 7, 8].map(seq => call(seq))], {
    running: true,
    toolActive: true,
  })
  history.append(result(5, 9, { toolView: card }))
  expect([2, 3, 4, 6, 7, 8].some(hidden)).toBe(false)
  history.append(result(7, 10, { toolFailed: true }))
  history.append(result(2, 11))
  history.append(result(3, 12))
  history.append(result(6, 13))
  history.append(result(8, 14))
  history.append(result(4, 15))
  history.turnStatus({ ...event, type: "status", running: false })
  expect(groups().map(group => group.textContent)).toEqual(["3 次工具调用", "3 次工具调用失败 1"])
  expect([1, 5, 9].some(hidden)).toBe(false)
  expect([10, 11, 12, 13, 14, 15].every(hidden)).toBe(true)
  groups()[0].click()
  expect([11, 12, 15].some(hidden)).toBe(false)
  expect([10, 13, 14].every(hidden)).toBe(true)
})

it("settles empty results using Host activity even when no output rows were emitted", () => {
  const { history } = setup([call(1), call(2), call(3)], { running: true, toolActive: false })
  expect([1, 2, 3].map(hidden)).toEqual([true, true, false])
  history.append(call(4))
  expect(hidden(3)).toBe(true)
  history.toolsIdle()
  expect(hidden(4)).toBe(false)
  history.append(call(5))
  history.append(call(6))
  history.append(result(6, 7))
  history.toolsIdle()
  history.append(call(8))
  expect([4, 5, 6, 7, 8].map(hidden)).toEqual([true, true, true, true, false])
})

it("anchors a prepended page to the surviving group", async () => {
  const { history, scroll } = setup(batch(6), { beforeSeq: 6, hasMore: true })
  row(6).getBoundingClientRect = () => ({ top: 12 }) as DOMRect
  const bounds = HTMLElement.prototype.getBoundingClientRect
  vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLElement) {
    return this.dataset.seq === "2" ? ({ top: 32 } as DOMRect) : bounds.call(this)
  })
  api.history.mockResolvedValueOnce({ messages: batch(2, 2), beforeSeq: 2, hasMore: false })
  history.root.querySelector<HTMLButtonElement>(".older")!.click()
  await vi.waitFor(() => expect(history.hasMore).toBe(false))
  expect(scroll.scrollTop).toBe(20)
  expect(groups()).toHaveLength(1)
})

it("keeps a folded turn anchored to its rebuilt summary instead of a detached button", async () => {
  const { history, scroll } = setup(batch(2), { beforeSeq: 1, hasMore: true, turns: [start, end] })
  const old = history.root.querySelector<HTMLElement>(".turn-process")!
  vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLElement) {
    return { top: !this.classList.contains("turn-process") ? 0 : this === old ? 12 : 32 } as DOMRect
  })
  api.history.mockResolvedValueOnce({
    messages: [{ role: "user", seq: 0, text: "prev" }],
    beforeSeq: 0,
    hasMore: false,
  })
  history.root.querySelector<HTMLButtonElement>(".older")!.click()
  await vi.waitFor(() => expect(history.hasMore).toBe(false))
  expect(scroll.scrollTop).toBe(20)
  expect(old.isConnected).toBe(false)
  expect(groups()[0].closest(".turn-hidden")).toBeTruthy()
})
