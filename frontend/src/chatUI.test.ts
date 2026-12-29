// @vitest-environment jsdom
import { afterEach, expect, it, vi } from "vitest"
import { ChatActivity } from "./chatActivity"
import { ChatUI, type HiddenChatUI } from "./chatUI"
import { tr } from "./i18n"

const subscribe = vi.hoisted(() => vi.fn())
vi.mock("./api", () => ({ subscribe }))

const visible = { turnFooter: false, tokenCount: false }
const tokens = { turnFooter: false, tokenCount: true }
const footer = { turnFooter: true, tokenCount: false }

function setup() {
  const apply = vi.fn()
  const entries: {
    next: (value: HiddenChatUI) => void
    fail: () => void
    done: () => void
    close: () => void
  }[] = []
  subscribe.mockImplementation((_method, _args, next, fail, _id, done) => {
    const close = vi.fn()
    entries.push({ next, fail, done, close })
    return close
  })
  return { ui: new ChatUI(apply), apply, entries }
}
afterEach(() => {
  vi.restoreAllMocks()
  vi.clearAllMocks()
})

it("uses a single scoped observer and emits only effective changes", () => {
  const { ui, apply, entries } = setup()
  ui.bind("", "")
  ui.bind("s", "")
  ui.bind("s", "one")
  ui.bind("s", "one")
  expect(subscribe).toHaveBeenCalledTimes(1)
  expect(subscribe.mock.calls[0].slice(0, 2)).toEqual(["chatUI", { sessionId: "s", scope: "one" }])
  entries[0].next(visible)
  entries[0].next(tokens)
  entries[0].next(tokens)
  expect(apply.mock.calls).toEqual([[tokens]])
  entries[0].next(visible)
  expect(apply).toHaveBeenLastCalledWith(visible)
  ui.close()
  ui.close()
  expect(entries[0].close).toHaveBeenCalledTimes(1)
  document.dispatchEvent(new Event("visibilitychange"))
  expect(subscribe).toHaveBeenCalledTimes(1)
})

it("forgets the prior host even when its session ID is reused and rejects late deliveries", () => {
  const { ui, apply, entries } = setup()
  ui.bind("s", "old")
  entries[0].next(tokens)
  ui.bind("s", "new")
  expect(entries[0].close).toHaveBeenCalledOnce()
  expect(apply.mock.calls).toEqual([[tokens], [visible]])
  entries[1].next(footer)
  entries[0].fail()
  entries[0].next(tokens)
  expect(apply).toHaveBeenLastCalledWith(footer)
  entries[1].done()
  entries[1].next(tokens)
  expect(apply).toHaveBeenLastCalledWith(visible)
  ui.bind("t", "latest")
  entries[2].next(footer)
  entries[2].fail()
  expect(apply).toHaveBeenLastCalledWith(visible)
  ui.close()
})

it("stops when hidden, rereads on resume and clears hidden values on close", () => {
  const hidden = vi.spyOn(document, "hidden", "get").mockReturnValue(true)
  const { ui, apply, entries } = setup()
  ui.bind("s", "one")
  expect(subscribe).not.toHaveBeenCalled()
  function change(value: boolean) {
    hidden.mockReturnValue(value)
    document.dispatchEvent(new Event("visibilitychange"))
  }
  change(false)
  entries[0].next(tokens)
  change(true)
  expect(entries[0].close).toHaveBeenCalledOnce()
  change(false)
  entries[1].next(footer)
  entries[0].next(tokens)
  expect(apply).toHaveBeenLastCalledWith(footer)
  ui.close()
  entries[1].next(tokens)
  expect(apply.mock.calls).toEqual([[tokens], [footer], [visible]])
})

it("synchronizes the eight known flags independently and drops unrelated host fields", () => {
  const { ui, apply, entries } = setup()
  ui.bind("s", "one")
  const all = {
    turnFooter: true,
    tokenCount: true,
    reasoningDetails: true,
    activityStrip: true,
    whaleTail: true,
    todoPill: true,
    goalBar: true,
    pluginCapsule: true,
  }
  const extra = { ...all, actions: ["x"] }
  entries[0].next(extra)
  expect(apply).toHaveBeenLastCalledWith(all)
  for (const key of Object.keys(all)) {
    const item = { ...visible, [key]: true }
    entries[0].next(item)
    expect(apply).toHaveBeenLastCalledWith(item)
    entries[0].next({ ...item })
  }
  expect(apply).toHaveBeenCalledTimes(9)
  ui.bind("s", "new")
  expect(apply).toHaveBeenLastCalledWith(visible)
  entries[0].next(extra)
  expect(apply).toHaveBeenLastCalledWith(visible)
  ui.close()
})

it("hides only the active label, never an error or its retry control", () => {
  const status = document.createElement("div")
  const activity = new ChatActivity(status)
  activity.setRunning(true)
  expect(status.textContent).toBe(tr("正在运行…"))
  activity.setHidden(true)
  expect(status.childNodes).toHaveLength(0)
  activity.setHidden(false)
  expect(status.textContent).toBe(tr("正在运行…"))
  const retry = document.createElement("button")
  status.replaceChildren("offline", retry)
  activity.setHidden(true)
  activity.relabel()
  activity.setHidden(false)
  expect(status.textContent).toBe("offline")
  expect(status.lastChild).toBe(retry)
  activity.setHidden(true)
  activity.setRunning(true)
  expect(status.childNodes).toHaveLength(0)
  activity.setRunning(false)
  activity.setHidden(false)
  expect(status.childNodes).toHaveLength(0)
})
