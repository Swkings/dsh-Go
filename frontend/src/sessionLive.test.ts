// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { SessionList } from "./sessions"
import { ReplyIndex } from "./replyIndex"

const api = vi.hoisted(() => ({ sessions: vi.fn(), loadSessionSeen: vi.fn(), saveSessionSeen: vi.fn() }))
const subscribe = vi.hoisted(() =>
  vi.fn((method: string, args: object, next: (data: object) => void, fail: (error: string) => void) =>
    vi.fn(),
  ),
)
vi.mock("./api", () => ({ api, subscribe }))

const row = { sessionId: "shared", title: "First", updatedAt: 5, running: false }
const child = { ...row, sessionId: "child", origin: "subagent", parentSessionId: "shared" }
const open = vi.fn()
let list: SessionList
const step = (delay = 0) => vi.advanceTimersByTimeAsync(delay)
const subscription = () => {
  const [method, , next, fail] = subscribe.mock.lastCall!
  expect(method).toBe("sessions")
  return { next, fail, stop: subscribe.mock.results.at(-1)!.value }
}

beforeEach(() => {
  vi.useFakeTimers()
  api.loadSessionSeen.mockResolvedValue({ scope: "host", baseline: null, seen: {} })
  api.saveSessionSeen.mockResolvedValue(undefined)
  api.sessions.mockResolvedValue([row, child])
  list = new SessionList(open, vi.fn(), vi.fn())
  list.reset(true)
})

afterEach(() => {
  list.reset(false)
  vi.useRealTimers()
  vi.resetAllMocks()
})

it("reads once after ready, updates unopened sessions, and reconciles the host list after turn end", async () => {
  const { next } = subscription()
  next({ type: "ready" })
  await step(500)
  list.select("child")
  next({ type: "status", sessionId: "shared", running: true })
  expect(list.root.querySelectorAll(".dot.online")).toHaveLength(1)
  next({ type: "status", sessionId: "child", running: true })
  expect(list.current?.running).toBe(true)
  next({ type: "status", sessionId: "child", running: false })
  await step(500)
  expect(api.sessions).toHaveBeenCalledOnce()
  next({ type: "status", sessionId: "shared", running: false })
  expect(list.root.querySelector(".dot.online")).toBeNull()
  api.sessions.mockResolvedValueOnce([{ ...row, title: "Updated" }])
  await step(400)
  expect(api.sessions).toHaveBeenCalledTimes(2)
  expect(list.root.textContent).toContain("Updated")
  expect(list.sessionIDs.has("child")).toBe(false)
})

it("does not overwrite a live status with an older response during debounce", async () => {
  const { next } = subscription()
  next({ type: "ready" })
  await step()
  list.select("shared")
  const pending = list.refresh()
  next({ type: "status", sessionId: "shared", running: true })
  await pending
  expect(list.current?.running).toBe(true)
  api.sessions.mockResolvedValueOnce([{ ...row, running: true, title: "New" }])
  await step(400)
  expect(list.current?.title).toBe("New")
})

it("coalesces changes during a read and ignores a late response and retired host callbacks", async () => {
  let resolve!: (value: unknown) => void
  api.sessions.mockReturnValueOnce(new Promise(yes => (resolve = yes)))
  const old = subscription()
  old.next({ type: "ready" })
  old.next({ type: "sessions" })
  old.next({ type: "status", sessionId: "shared", running: true })
  await step(400)
  expect(api.sessions).toHaveBeenCalledTimes(2)
  resolve([])
  await step()
  expect(list.sessionIDs.has("shared")).toBe(true)
  old.next({ type: "sessions" })
  list.reset(true)
  expect(old.stop).toHaveBeenCalledOnce()
  subscription().next({ type: "ready" })
  await step()
  old.next({ type: "status", sessionId: "shared", running: true })
  old.next({ type: "sessions" })
  old.fail("old failure")
  await step(500)
  expect(api.sessions).toHaveBeenCalledTimes(3)
  expect(list.root.querySelector(".dot.online, .problem")).toBeNull()
  subscription().next({ type: "ready" })
  await step()
  expect(api.sessions).toHaveBeenCalledTimes(4)
})

it("retains HTTP access when the event stream fails and retries on manual refresh", async () => {
  subscription().fail("dsh/mux-disconnected")
  await step(400)
  expect(list.sessionIDs.has("shared")).toBe(true)
  expect(list.root.querySelector(".problem")).not.toBeNull()
  list.root.querySelector<HTMLButtonElement>(".sessions-head button")!.click()
  expect(subscribe).toHaveBeenCalledTimes(2)
  subscription().next({ type: "ready" })
  await step(500)
  expect(list.root.querySelector(".problem")).toBeNull()
  expect(api.sessions).toHaveBeenCalledTimes(2)
})

it("filters pending roots and opens the exact child request, preserving the normal parent link", async () => {
  const nested = { ...child, sessionId: "nested", parentSessionId: "child", title: "Nested" }
  api.sessions.mockResolvedValue([
    row,
    { ...child, title: "Job" },
    nested,
    { ...row, sessionId: "other", title: "Other" },
  ])
  const { next } = subscription()
  next({ type: "ready" })
  next({ type: "attention", pending: { nested: "approval", shared: "question", child: "plan" } })
  await step()
  const filter = list.root.querySelector<HTMLButtonElement>(".session-pending-filter")!
  expect(filter.hidden).toBe(false)
  expect(filter.textContent).toContain("1")
  const mark = () => list.root.querySelector<HTMLButtonElement>(".session-pending")!
  expect(mark().textContent).toBe("待确认")
  filter.click()
  expect(list.root.querySelectorAll(".session-row")).toHaveLength(1)
  expect(list.root.querySelector(".session-summary")?.textContent).toBe("First")
  mark().click()
  expect(open).toHaveBeenLastCalledWith("nested")
  next({ type: "attention", pending: { shared: "question", child: "plan" } })
  expect(mark().textContent).toBe("计划待审")
  mark().click()
  expect(open).toHaveBeenLastCalledWith("child")
  next({ type: "attention", pending: { shared: "question" } })
  expect(mark().textContent).toBe("待回答")
  next({ type: "attention" })
  expect(mark()).toBeNull()
  expect(filter.hidden).toBe(true)
  expect(list.root.querySelectorAll(".session-row")).toHaveLength(4)
  list.root.querySelector<HTMLButtonElement>(".session-row button")!.click()
  expect(open).toHaveBeenLastCalledWith("shared")
  await step(500)
  expect(api.sessions).toHaveBeenCalledOnce()
})

it("retains fork targets under collapsed versions and drops archived and disconnected requests", async () => {
  const fork = { ...row, sessionId: "copy", parentSessionId: "shared", title: "Copy" }
  api.sessions.mockResolvedValue([row, fork])
  const old = subscription()
  old.next({ type: "ready" })
  await step()
  list.setReplyIndex(
    new ReplyIndex({
      forks: [{ parentSessionId: "shared", parentPromptSeq: 1, childSessionId: "copy", childPromptSeq: 1 }],
      recent: ["copy"],
    }),
  )
  const mark = () => list.root.querySelector<HTMLButtonElement>(".session-pending")
  const attention = { type: "attention", pending: { shared: "question" } }
  old.next(attention)
  expect(list.root.querySelectorAll(".session-row")).toHaveLength(1)
  expect(list.root.querySelector(".session-summary")?.textContent).toBe("Copy")
  mark()!.click()
  expect(open).toHaveBeenCalledWith("shared")
  list.organize([], ["shared"])
  expect(mark()).toBeNull()
  list.organize([], [])
  expect(mark()).not.toBeNull()
  old.next({ type: "ready" })
  await step()
  expect(mark()).toBeNull()
  old.next(attention)
  old.fail("offline")
  expect(mark()).toBeNull()
  list.reset(true)
  subscription().next({ type: "ready" })
  await step()
  old.next(attention)
  expect(mark()).toBeNull()
})

const filter = (kind: string) => list.root.querySelector<HTMLButtonElement>(".session-" + kind + "-filter")!
const marks = () => list.root.querySelectorAll(".dot.unread").length

it("seeds on a nonempty host inventory, remembers older views and keeps the empty unread filter selected", async () => {
  api.sessions.mockResolvedValueOnce([])
  subscription().next({ type: "ready" })
  await step()
  expect(api.saveSessionSeen).not.toHaveBeenCalled()
  const latest = { ...row, sessionId: "latest", updatedAt: 20 }
  api.sessions.mockResolvedValue([row, latest])
  await list.refresh()
  await step()
  expect(api.saveSessionSeen).toHaveBeenLastCalledWith({ scope: "host", baseline: 20, seen: {} })
  expect(marks()).toBe(0)
  list.setVisible(true)
  list.select("shared")
  list.select("")
  api.sessions.mockResolvedValue([{ ...row, updatedAt: 6 }, latest])
  await list.refresh()
  await step()
  expect(api.saveSessionSeen).toHaveBeenLastCalledWith({ scope: "host", baseline: 20, seen: { shared: 5 } })
  expect(marks()).toBe(1)
  filter("unread").click()
  expect(list.root.querySelectorAll(".session-row")).toHaveLength(1)
  list.select("shared")
  expect(list.root.textContent).toContain("没有未读对话")
  expect(filter("unread").getAttribute("aria-pressed")).toBe("true")
  filter("unread").click()
  expect(filter("unread").hidden).toBe(true)
  await step()
  expect(api.saveSessionSeen).toHaveBeenLastCalledWith({ scope: "host", baseline: 20, seen: { shared: 6 } })
})

it("uses physical IDs before collapsing versions and separates running, archived, blank and child sessions", async () => {
  const fork = { ...row, sessionId: "fork", title: "Copy", updatedAt: 8 }
  subscription().next({ type: "ready" })
  await step()
  list.setReplyIndex(
    new ReplyIndex({
      forks: [{ parentSessionId: "shared", parentPromptSeq: 1, childSessionId: "fork", childPromptSeq: 1 }],
      recent: ["fork"],
    }),
  )
  api.sessions.mockResolvedValue([
    { ...row, updatedAt: 7 },
    { ...fork, running: true },
    { ...child, updatedAt: 12, running: true },
    { ...row, sessionId: "blank", blank: true, updatedAt: 20 },
    { ...row, sessionId: "hidden", updatedAt: 18 },
  ])
  list.organize([], ["hidden"])
  await list.refresh()
  expect(marks()).toBe(0)
  expect(filter("running").textContent).toBe("运行中 · 1")
  expect(filter("unread").textContent).toBe("未读 · 1")
  filter("running").click()
  expect(list.root.querySelector(".session-summary")?.textContent).toBe("Copy")
  filter("unread").click()
  expect(filter("running").getAttribute("aria-pressed")).toBe("false")
  expect(list.root.querySelector(".session-summary")?.textContent).toBe("First")
  list.root.querySelector<HTMLButtonElement>(".session-row button")!.click()
  expect(open).toHaveBeenLastCalledWith("shared")
  subscription().next({ type: "status", sessionId: "fork", running: false })
  expect(filter("unread").textContent).toBe("未读 · 2")
  list.setVisible(true)
  list.select("fork")
  expect(marks()).toBe(1)
  list.reset(true)
  expect(filter("unread").hidden).toBe(true)
})

it("records only the visible chat and merges views made while the stored bookmarks load", async () => {
  let release!: (x: object) => void
  api.loadSessionSeen.mockReturnValueOnce(new Promise(resolve => (release = resolve)))
  list.reset(true)
  subscription().next({ type: "ready" })
  await step()
  list.setVisible(true)
  list.select("shared")
  list.setVisible(false)
  api.sessions.mockResolvedValue([{ ...row, updatedAt: 9 }, child])
  await list.refresh()
  list.select("")
  expect(marks()).toBe(0)
  release({ scope: "slow", baseline: 0, seen: { shared: 2, child: 7, gone: 10 } })
  await step()
  expect(marks()).toBe(1)
  expect(api.saveSessionSeen).toHaveBeenLastCalledWith({
    scope: "slow",
    baseline: 0,
    seen: { shared: 5, child: 7 },
  })
  list.setVisible(true)
  list.select("shared")
  await step()
  expect(api.saveSessionSeen).toHaveBeenLastCalledWith({
    scope: "slow",
    baseline: 0,
    seen: { shared: 9, child: 7 },
  })
})

it("ignores old-host loads and preserves in-memory behavior without a persistence scope", async () => {
  let release!: (x: object) => void
  api.loadSessionSeen
    .mockReturnValueOnce(new Promise(resolve => (release = resolve)))
    .mockRejectedValueOnce(new Error("locked"))
  list.reset(true)
  list.reset(true)
  subscription().next({ type: "ready" })
  await step()
  release({ scope: "old", baseline: 0, seen: {} })
  await step()
  expect(marks()).toBe(0)
  api.sessions.mockResolvedValue([{ ...row, updatedAt: 10 }])
  await list.refresh()
  expect(marks()).toBe(1)
  list.select("shared")
  list.setVisible(true)
  list.select("")
  await step()
  expect(marks()).toBe(0)
  expect(api.saveSessionSeen).not.toHaveBeenCalled()
})

it("serializes full snapshots and stops writing after a storage failure", async () => {
  let reject!: (error: Error) => void
  api.saveSessionSeen.mockReturnValueOnce(new Promise((_, fail) => (reject = fail)))
  subscription().next({ type: "ready" })
  await step()
  list.setVisible(true)
  list.select("shared")
  await step()
  expect(api.saveSessionSeen).toHaveBeenCalledTimes(1)
  reject(new Error("locked"))
  await step()
  expect(api.saveSessionSeen).toHaveBeenCalledTimes(1)
  list.select("")
  api.sessions.mockResolvedValue([{ ...row, updatedAt: 8 }])
  await list.refresh()
  expect(marks()).toBe(1)
  list.select("shared")
  list.select("")
  expect(marks()).toBe(0)
})

it("按工作区成员过滤活动和归档会话，主机更新与删除及时重算", async () => {
  const choose = vi.fn()
  list.reset(false)
  list = new SessionList(open, vi.fn(), vi.fn(), choose)
  list.reset(true)
  const outside = { ...row, sessionId: "elsewhere", title: "Outside", running: true }
  const old = { ...row, sessionId: "old", title: "Archived" }
  api.sessions.mockResolvedValueOnce([outside, row, old])
  await list.refresh()
  list.organize(["elsewhere"], ["old"])
  const a = { workspaceId: "a", title: "A", path: "/one", sessionIds: ["shared", "old"] }
  const b = { workspaceId: "b", title: "B", path: "/two", sessionIds: ["elsewhere"] }
  const spaces = new Map([["a", a], ["b", b]])
  list.workspace.setWorkspaces(spaces)
  const picker = list.root.querySelector<HTMLSelectElement>(".session-workspace")!
  const rows = () => list.root.querySelector(".session-list")!.textContent
  picker.value = "a"
  picker.dispatchEvent(new Event("change"))
  expect(choose).toHaveBeenLastCalledWith("a", "A · /one", false)
  expect(rows()).toContain("First")
  expect(rows()).not.toContain("Outside")
  expect(list.root.querySelector<HTMLButtonElement>(".session-running-filter")!.hidden).toBe(true)
  const archived = list.root.querySelector<HTMLButtonElement>(".session-archived-filter")!
  archived.click()
  expect(rows()).toContain("Archived")
  expect(rows()).not.toContain("First")
  archived.click()
  spaces.set("a", { ...a, title: "Renamed", sessionIds: ["elsewhere"] })
  list.workspace.setWorkspaces(spaces)
  expect(choose).toHaveBeenLastCalledWith("a", "Renamed · /one", false)
  expect(rows()).toContain("Outside")
  expect(rows()).not.toContain("First")
  expect(archived.hidden).toBe(true)
  document.body.innerHTML = '<div id="notice"></div>'
  spaces.delete("a")
  list.workspace.setWorkspaces(spaces)
  expect(picker.value).toBe("")
  expect(choose).toHaveBeenLastCalledWith("", "", false)
  expect(rows()).toContain("First")
  picker.value = "b"
  picker.dispatchEvent(new Event("change"))
  list.reset(false)
  expect(picker.hidden).toBe(true)
  expect(choose).toHaveBeenLastCalledWith("", "", false)
})
