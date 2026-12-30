// @vitest-environment jsdom
import { expect, it, vi } from "vitest"
import { recentWorkspace, RemoteWorkspace } from "./recentWorkspace"

const first = {
  workspaceId: "one",
  title: "Newest",
  path: "/one",
  sessionIds: ["missing", "old"],
  createdAt: "2025-05-01T00:00:00Z",
}
const second = { workspaceId: "two", title: "Other", path: "/two", sessionIds: ["prior", "new"] }
const spaces = new Map([
  [first.workspaceId, first],
  [second.workspaceId, second],
])

it("ranks by the most recent attached session, or the creation date for unused workspaces", () => {
  const old = { sessionId: "old", updatedAt: 9 }
  const newest = { sessionId: "new", updatedAt: 13 }
  const prior = { sessionId: "prior", updatedAt: 1 }
  expect(recentWorkspace(spaces.values(), [old, prior, newest])).toBe(second)
  expect(recentWorkspace(spaces.values(), [prior, newest])).toBe(first)
  expect(recentWorkspace(spaces.values(), [old, { ...newest, updatedAt: 9 }])).toBe(first)
  expect(recentWorkspace([], [])).toBeUndefined()
})

it("uses the host default after three seconds and accepts a late list only on the next request", async () => {
  vi.useFakeTimers()
  try {
    const remote = new RemoteWorkspace(vi.fn())
    remote.registry(spaces)
    const done = vi.fn()
    const pending = remote.destination().then(done)
    await vi.advanceTimersByTimeAsync(2999)
    expect(done).not.toHaveBeenCalled()
    await vi.advanceTimersByTimeAsync(1)
    await pending
    expect(done).toHaveBeenCalledExactlyOnceWith("")
    remote.sessions([])
    expect(await remote.destination()).toBe("one")
    remote.registry(null)
    expect(await remote.destination()).toBe("")
    expect(vi.getTimerCount()).toBe(0)
  } finally {
    vi.useRealTimers()
  }
})
