// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { SessionList } from "./sessions"

const api = vi.hoisted(() => ({ sessions: vi.fn() }))
const subscribe = vi.hoisted(() =>
  vi.fn((method: string, args: object, next: (data: object) => void, fail: (error: string) => void) => vi.fn()),
)
vi.mock("./api", () => ({ api, subscribe }))

const row = { sessionId: "shared", title: "First", updatedAt: 5, running: false }
const child = { ...row, sessionId: "child", origin: "subagent", parentSessionId: "shared" }
let list: SessionList
const step = (delay = 0) => vi.advanceTimersByTimeAsync(delay)
const subscription = () => {
  const [method, , next, fail] = subscribe.mock.lastCall!
  expect(method).toBe("sessions")
  return { next, fail, stop: subscribe.mock.results.at(-1)!.value }
}

beforeEach(() => {
  vi.useFakeTimers()
  api.sessions.mockResolvedValue([row, child])
  list = new SessionList(vi.fn(), vi.fn(), vi.fn())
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
