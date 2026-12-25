import { expect, it } from "vitest"
import { ReplyIndex } from "./replyIndex"

function fork(
  parentSessionId: string,
  parentPromptSeq: number,
  childSessionId: string,
  childPromptSeq?: number,
  edited = false,
) {
  return { parentSessionId, parentPromptSeq, childSessionId, childPromptSeq, edited }
}

const version = (sessionId: string, promptSeq: number) => ({ sessionId, promptSeq })
const rows = (...ids: string[]) => ids.map(sessionId => ({ sessionId, title: sessionId.toUpperCase() }))

it("resolves each turn independently when a fork replaces an inherited question", () => {
  const index = new ReplyIndex({
    forks: [fork("a", 10, "b", 14), fork("b", 40, "c", 46), fork("c", 14, "d", 17), fork("b", 40, "e", 39, true)],
  })
  const first = [version("a", 10), version("b", 14), version("d", 17)]
  const second = [version("b", 40), version("c", 46), version("e", 39)]
  expect(index.selectionFor("c", 14)).toEqual({ versions: first, index: 1, hasEdits: false })
  expect(index.selectionFor("d", 17)).toEqual({ versions: first, index: 2, hasEdits: false })
  expect(index.selectionFor("c", 46)).toEqual({ versions: second, index: 1, hasEdits: true })
  expect(index.selectionFor("e", 39)).toEqual({ versions: second, index: 2, hasEdits: true })
  expect(index.selectionFor("a", 40)).toBeUndefined()
  expect(index.selectionFor("d", 46)).toBeUndefined()
  expect(index.sessionIdsFor("c")).toEqual(new Set(["a", "b", "c", "d", "e"]))
})

it("preserves the ordered versions after repeated retries of the replacement itself", () => {
  const index = new ReplyIndex({
    forks: [fork("a", 23, "b", 24), fork("b", 24, "c", 24), fork("c", 24, "d", 22, true)],
  })
  expect(index.selectionFor("c", 24)).toEqual({
    versions: [version("a", 23), version("b", 24), version("c", 24), version("d", 22)],
    index: 2,
    hasEdits: true,
  })
  expect(index.selectionFor("b", 23)).toBeUndefined()
  expect(index.selectionFor("d", 24)).toBeUndefined()
})

it("uses a surviving prefix after its author disappears and omits inaccessible answers", () => {
  const index = new ReplyIndex({
    forks: [fork("a", 10, "b", 14), fork("b", 40, "c", 46), fork("a", 10, "d", 17)],
  })
  const available = new Set(["a", "c", "d"])
  expect(index.selectionFor("a", 10, new Set(["a", "c"]))?.versions).toEqual([version("a", 10), version("c", 14)])
  expect(index.selectionFor("c", 14, available)).toEqual({
    versions: [version("a", 10), version("c", 14), version("d", 17)],
    index: 1,
    hasEdits: false,
  })
  expect(index.selectionFor("c", 46, available)).toBeUndefined()
  expect(index.selectionFor("a", 10, new Set(["d"]))?.index).toBe(0)
})

it("prefers the most recently opened continuation carrying this exact answer", () => {
  const recent = ["b", "c", "pending", "a"]
  const index = new ReplyIndex({
    forks: [fork("a", 10, "b", 14), fork("b", 40, "c", 46), fork("c", 70, "pending")],
    recent,
  })
  expect(index.selectionFor("a", 10)?.versions).toEqual([version("a", 10), version("c", 14)])
  expect(index.selectionFor("c", 14)?.index).toBe(1)
  expect(index.selectionFor("a", 10, new Set(["a", "b"]))?.versions[1]).toEqual(version("b", 14))
  expect(recent).toEqual(["b", "c", "pending", "a"])
})

it("waits for a durable receipt before showing a pending child as a selectable version", () => {
  const list = rows("b", "ordinary", "a")
  const waiting = new ReplyIndex({ forks: [fork("a", 10, "b", undefined, true)], recent: ["b"] })
  expect(waiting.needsPrompt("b")).toBe(true)
  expect(waiting.needsPrompt("a")).toBe(false)
  expect(waiting.selectionFor("a", 10)).toBeUndefined()
  expect(waiting.collapse(list)).toEqual(rows("ordinary", "a"))
  expect(waiting.collapse(rows("b"))).toEqual(rows("b"))
  const ready = new ReplyIndex({ forks: [fork("a", 10, "b", 14, true)], recent: ["b"] })
  expect(ready.needsPrompt("b")).toBe(false)
  expect(ready.collapse(list)).toEqual(rows("b", "ordinary"))
  expect(ready.selectionFor("b", 14)?.hasEdits).toBe(true)
  expect(ready.selectionFor("b", 15)).toBeUndefined()
  expect(list).toEqual(rows("b", "ordinary", "a"))
})

it("collapses only eligible rows while preserving host order and real action targets", () => {
  const index = new ReplyIndex({ forks: [fork("a", 10, "b", 14)], recent: ["b", "a"] })
  const all = rows("b", "ordinary", "a")
  expect(index.collapse(all)).toEqual(rows("ordinary", "a"))
  expect(index.collapse(all.slice(0, 1))[0]).toBe(all[0])
  expect(index.drawerGroupId("b")).toBe("a")
  expect(index.sessionIdsFor("ordinary")).toEqual(new Set(["ordinary"]))
  expect(new ReplyIndex({ forks: null, recent: null }).collapse(all)).toEqual(all)
})

it("keeps independent host snapshots isolated even when session IDs match", () => {
  const local = new ReplyIndex({ forks: [fork("a", 10, "b", 14)] })
  const remote = new ReplyIndex({ forks: [fork("a", 10, "r", 0)] })
  expect(remote.selectionFor("a", 10)?.versions[1]).toEqual(version("r", 0))
  expect(local.selectionFor("a", 10)?.versions[1]).toEqual(version("b", 14))
  expect(remote.selectionFor("b", 14)).toBeUndefined()
  expect(new ReplyIndex().selectionFor("a", 10)).toBeUndefined()
})
