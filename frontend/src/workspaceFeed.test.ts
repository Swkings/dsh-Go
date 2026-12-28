import { expect, it, vi } from "vitest"
import { WorkspaceFeed } from "./workspaceFeed"

const subscribe = vi.hoisted(() =>
  vi.fn((_method: string, _args: object, _next: (frame: object) => void, _fail: (error: string) => void) =>
    vi.fn(),
  ),
)
vi.mock("./api", () => ({ subscribe }))

it("工作区与最近对话复用同一订阅，离开页面不丢归档更新，换主机丢弃晚到帧", () => {
  const organize = vi.fn()
  const page = vi.fn()
  const feed = new WorkspaceFeed(organize)
  feed.reset(true)
  const [method, , next, fail] = subscribe.mock.calls[0]
  expect(method).toBe("workspace/follow")
  next({ type: "baseline", value: { items: [{ workspaceId: "a" }], pinnedSessionIds: ["a1"] } })
  expect(organize).toHaveBeenLastCalledWith(["a1"], [])
  const leave = feed.watch(page)
  expect(page).toHaveBeenCalledOnce()
  next({ type: "upsert", workspace: { workspaceId: "b" } })
  next({ type: "order", workspaceIds: ["b", "a"] })
  expect([...feed.spaces.keys()]).toEqual(["b", "a"])
  expect(organize).toHaveBeenCalledOnce()
  next({ type: "remove", workspaceId: "a" })
  expect([...feed.spaces.keys()]).toEqual(["b"])
  leave()
  next({ type: "archived", archivedSessionIds: ["s"] })
  next({ type: "pinned", pinnedSessionIds: ["b1"] })
  expect(organize).toHaveBeenLastCalledWith(["b1"], ["s"])
  expect(page).toHaveBeenCalledTimes(4)
  expect(subscribe).toHaveBeenCalledOnce()
  next({ type: "replace", value: { items: [] } })
  expect(organize).toHaveBeenLastCalledWith([], [])
  feed.reset(true)
  expect(subscribe.mock.results[0].value).toHaveBeenCalledOnce()
  next({ type: "pinned", pinnedSessionIds: ["stale"] })
  fail("stale")
  expect(feed.error).toBe("")
  expect(feed.pinned).toEqual([])
  expect(feed.loaded).toBe(false)
  const [, , , failed] = subscribe.mock.calls[1]
  failed("offline")
  feed.watch(page)
  feed.watch(page)
  expect(subscribe).toHaveBeenCalledTimes(3)
  feed.reset(false)
  expect(subscribe.mock.results[2].value).toHaveBeenCalledOnce()
})

it("侧栏同步顺序、增删及替换，换主机后忽略旧工作区", () => {
  const orders: string[][] = []
  const feed = new WorkspaceFeed(vi.fn(), spaces => orders.push([...spaces.keys()]))
  feed.reset(true)
  const [, , next] = subscribe.mock.lastCall!
  next({ type: "baseline", value: { items: [{ workspaceId: "a" }] } })
  next({ type: "upsert", workspace: { workspaceId: "b" } })
  next({ type: "order", workspaceIds: ["b", "a"] })
  next({ type: "remove", workspaceId: "a" })
  next({ type: "replace", value: { items: [] } })
  feed.reset(false)
  next({ type: "upsert", workspace: { workspaceId: "late" } })
  expect(orders).toEqual([["a"], ["a", "b"], ["b", "a"], ["b"], []])
})
