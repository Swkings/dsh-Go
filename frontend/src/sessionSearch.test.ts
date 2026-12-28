// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { SessionList } from "./sessions"
import { SessionArchive } from "./sessionArchive"
import { ReplyIndex } from "./replyIndex"

const api = vi.hoisted(() => ({
  sessions: vi.fn(),
  loadSessionSeen: async () => ({ scope: "", baseline: null, seen: {} }),
  searchSessions: vi.fn(),
  promptConnection: vi.fn(),
  unarchiveSession: vi.fn(),
}))
vi.mock("./api", () => ({
  api,
  subscribe: (_: string, __: unknown, next: (event: unknown) => void) => {
    queueMicrotask(() => next({ type: "ready" }))
    return vi.fn()
  },
}))

const rows = [
  { sessionId: "new", title: "Plan", updatedAt: 5, cwd: "/team/May" },
  { sessionId: "old", title: "Ｆｉｌｅ PLAN", updatedAt: 4, cwd: "/team/may" },
  { sessionId: "branch", title: "Product", updatedAt: 3, cwd: "/dev" },
  { sessionId: "arch", title: "设计文档", updatedAt: 1, cwd: "/dev" },
]
const open = vi.fn()
let list: SessionList
let input: HTMLInputElement
const step = (delay = 250) => vi.advanceTimersByTimeAsync(delay)
const titles = () => [...list.root.querySelectorAll(".session-summary .truncate")].map(e => e.textContent)

function type(value: string) {
  input.value = value
  input.dispatchEvent(new InputEvent("input"))
}

function search() {
  let resolve!: (result: unknown) => void
  let reject!: (error: Error) => void
  const promise = new Promise((yes, no) => {
    resolve = yes
    reject = no
  })
  const cancel = vi.fn()
  api.searchSessions.mockReturnValueOnce(Object.assign(promise, { cancel }))
  return { resolve, reject, cancel }
}

beforeEach(async () => {
  vi.useFakeTimers()
  api.sessions.mockResolvedValue(rows)
  api.promptConnection.mockResolvedValue("host")
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
  list = new SessionList(open, vi.fn(), vi.fn())
  document.body.replaceChildren(list.root)
  input = list.root.querySelector("input")!
  list.reset(true, new SessionArchive(() => true))
  await step(0)
})

afterEach(() => {
  list.reset(false)
  vi.useRealTimers()
  vi.resetAllMocks()
})

it("折叠最近选中的版本，搜索仍能打开原始会话，断开后同名 ID 不继承关系", async () => {
  list.setReplyIndex(
    new ReplyIndex({
      forks: [{ parentSessionId: "old", parentPromptSeq: 2, childSessionId: "new", childPromptSeq: 4 }],
      recent: ["new", "old"],
    }),
  )
  expect(titles()).toEqual(["Ｆｉｌｅ PLAN", "Product", "设计文档"])
  expect(list.sessionIDs).toEqual(new Set(rows.map(row => row.sessionId)))
  type("plan")
  expect(titles()).toEqual(["Plan", "Ｆｉｌｅ PLAN"])
  list.root.querySelector<HTMLButtonElement>(".session-row button")!.click()
  expect(open).toHaveBeenCalledExactlyOnceWith("new")
  list.reset(true)
  await step(0)
  expect(titles()).toHaveLength(4)
})

it("filters immediately across title, working directory and ID with full-width and multi-word input", () => {
  type("ＭＡＹ　plan plan")
  expect(titles()).toEqual(["Plan", "Ｆｉｌｅ PLAN"])
  type("oLd file")
  expect(titles()).toEqual(["Ｆｉｌｅ PLAN"])
  expect(list.root.querySelector("mark")?.textContent).toBe("Ｆｉｌｅ")
  expect(api.searchSessions).not.toHaveBeenCalled()
})

it("waits for committed IME text and debounces without submitting a duplicate final input", async () => {
  const pending = search()
  input.dispatchEvent(new CompositionEvent("compositionstart"))
  type("she")
  await step(400)
  type("设计")
  input.dispatchEvent(new CompositionEvent("compositionend"))
  type("设计")
  await step(249)
  expect(api.searchSessions).not.toHaveBeenCalled()
  expect(titles()).toEqual(["设计文档"])
  await step(1)
  expect(api.searchSessions).toHaveBeenCalledExactlyOnceWith("设计")
  pending.resolve({ items: null })
  await step(0)
  expect(list.root.textContent).not.toContain("正在搜索")
})

it("keeps recent names first, then ranked visible hits, rendering masked plain-text snippets once", async () => {
  const pending = search()
  type("Plan")
  await step()
  type("  plan ")
  pending.resolve({
    items: [
      { sessionId: "gone", snippet: "removed" },
      { sessionId: "arch", snippet: "👩🏽‍💻 Product strategy notes for the Q2 plan" },
      { sessionId: "old", snippet: "Plan token=exampleFixture <img>" },
      { sessionId: "old", snippet: "duplicate" },
      { sessionId: "branch", snippet: "plan changes" },
    ],
    hasMore: true,
    partial: true,
  })
  await step()
  expect(api.searchSessions).toHaveBeenCalledOnce()
  expect(titles()).toEqual(["Plan", "Ｆｉｌｅ PLAN", "设计文档", "Product"])
  expect(list.root.querySelectorAll(".session-summary small")).toHaveLength(3)
  expect(list.root.querySelector("small mark")?.textContent).toBe("Plan")
  expect(list.root.querySelector("img")).toBeNull()
  expect(list.root.textContent).toContain("token=•••••• <img>")
  expect(list.root.innerHTML).not.toMatch(/removed|duplicate|exampleFixture/)
  expect(list.root.textContent).toContain("仅搜索了部分会话")
  expect(list.root.textContent).toContain("还有更多匹配消息")
  const result = list.root.querySelectorAll<HTMLButtonElement>(".session-row button:first-child")[2]
  expect(result.querySelector("small")?.textContent).toMatch(/^….*plan$/)
  result.click()
  expect(open).toHaveBeenCalledExactlyOnceWith("arch")
  api.sessions.mockResolvedValueOnce(rows.slice(0, 3))
  await list.refresh()
  expect(titles()).not.toContain("设计文档")
})

it("cancels superseded and cleared lookups, ignoring late successes and failures", async () => {
  const first = search(),
    second = search()
  type("plan")
  await step()
  type("design")
  await step()
  expect(first.cancel).toHaveBeenCalledOnce()
  first.resolve({ items: [{ sessionId: "arch", snippet: "old hit" }] })
  await step(0)
  expect(list.root.textContent).not.toContain("old hit")
  type("")
  expect(second.cancel).toHaveBeenCalledOnce()
  second.reject(new Error("dsh/search-failed"))
  await step(0)
  expect(titles()).toHaveLength(4)
  expect(list.root.textContent).not.toContain("正文搜索失败")
})

it("suspends before a host swap and never sends the old query to the next host", async () => {
  const pending = search()
  type("private")
  await step(100)
  list.suspendSearch()
  await step()
  expect(api.searchSessions).not.toHaveBeenCalled()
  list.resumeSearch()
  await step()
  expect(api.searchSessions).toHaveBeenCalledExactlyOnceWith("private")
  list.suspendSearch()
  list.reset(true)
  list.resumeSearch()
  pending.resolve({ items: [{ sessionId: "new", snippet: "previous host" }] })
  await step()
  expect(pending.cancel).toHaveBeenCalledOnce()
  expect(api.searchSessions).toHaveBeenCalledOnce()
  expect(input.value).toBe("")
  expect(list.root.textContent).not.toContain("previous host")
})

it("allows retry after timeouts and preserves title matches when message search is unavailable", async () => {
  const first = search(),
    retry = search()
  type("plan")
  await step()
  first.reject(new Error("dsh/search-timeout"))
  await step(0)
  expect(list.root.textContent).toContain("正文搜索超时")
  list.root.querySelector<HTMLButtonElement>(".session-search-status button")!.click()
  expect(api.searchSessions).toHaveBeenCalledTimes(2)
  retry.reject(new Error("dsh/search-unavailable"))
  await step(0)
  expect(list.root.textContent).toContain("暂不支持正文搜索")
  expect(titles()).toEqual(["Plan", "Ｆｉｌｅ PLAN"])
  expect(list.root.querySelector(".session-search-status button")).toBeNull()
})

it("does not send a query over the host limit", async () => {
  type("設".repeat(501))
  await step()
  expect(api.searchSessions).not.toHaveBeenCalled()
  expect(list.root.textContent).toContain("500")
})

it("keeps keyboard focus on the same local result when host hits arrive and skips IME commands", async () => {
  const pending = search()
  const press = (key: string, isComposing = false) =>
    document.activeElement!.dispatchEvent(
      new KeyboardEvent("keydown", { key, isComposing, bubbles: true, cancelable: true }),
    )
  input.focus()
  type("plan")
  press("Enter", true)
  expect(open).not.toHaveBeenCalled()
  press("ArrowDown")
  expect(document.activeElement?.textContent).toBe("Plan")
  press("ArrowDown")
  expect(document.activeElement?.textContent).toBe("Ｆｉｌｅ PLAN")
  await step()
  pending.resolve({ items: [{ sessionId: "branch", snippet: "Latest plan" }] })
  await step(0)
  expect(document.activeElement?.textContent).toBe("Ｆｉｌｅ PLAN")
  press("ArrowDown")
  expect(document.activeElement?.textContent).toContain("Latest plan")
  press("ArrowDown")
  expect(document.activeElement?.textContent).toBe("Plan")
  press("ArrowUp")
  expect(document.activeElement?.textContent).toContain("Latest plan")
  press("Escape")
  expect(document.activeElement).toBe(input)
  press("Enter")
  expect(open).toHaveBeenCalledExactlyOnceWith("new")
  press("Escape")
  expect(input.value).toBe("")
  expect(titles()).toHaveLength(4)
})

it("cancels a direct disconnect and retains no hidden or late result", async () => {
  const pending = search()
  type("private")
  await step()
  list.reset(false)
  pending.resolve({ items: [{ sessionId: "old", snippet: "private record" }] })
  await step()
  expect(pending.cancel).toHaveBeenCalledOnce()
  expect(input.parentElement!.hidden).toBe(true)
  expect(list.root.innerHTML).not.toContain("private")
})

it("merges overlapping highlights without losing the original text or splitting an emoji", async () => {
  const pending = search()
  type("plan lane")
  await step()
  pending.resolve({ items: [{ sessionId: "branch", snippet: "Long introduction🧭abcdefghijklmPlanet" }] })
  await step(0)
  const preview = list.root.querySelector(".session-summary small")!
  expect(preview.textContent).toBe("…🧭abcdefghijklmPlanet")
  expect(preview.querySelectorAll("mark")).toHaveLength(1)
  expect(preview.querySelector("mark")?.textContent).toBe("Plane")
})

it("按主机的置顶顺序显示版本组，先排除归档分支再选择代表会话", async () => {
  list.setReplyIndex(
    new ReplyIndex({
      forks: [{ parentSessionId: "old", parentPromptSeq: 1, childSessionId: "new", childPromptSeq: 1 }],
      recent: ["new"],
    }),
  )
  list.organize(["arch", "old", "new"], [])
  expect(titles()).toEqual(["设计文档", "Plan", "Product"])
  expect(list.root.querySelector(".session-list h3")?.textContent).toBe("已置顶")
  list.select("new")
  list.organize(["branch", "old"], ["new"])
  expect(titles()).toEqual(["Product", "Ｆｉｌｅ PLAN", "设计文档"])
  expect(list.current?.sessionId).toBe("new")
  expect(list.sessionIDs.has("new")).toBe(true)
  await list.refresh()
  const hit = search()
  type("plan")
  await step()
  hit.resolve({ items: [{ sessionId: "new", snippet: "Plan" }] })
  await step(0)
  expect(titles()).toEqual(["Ｆｉｌｅ PLAN", "Plan"])
  expect(list.root.querySelector(".session-list h3:last-of-type")?.textContent).toBe("已归档")
  list.organize([], [])
  expect(titles()).toEqual(["Plan", "Ｆｉｌｅ PLAN"])
  list.organize(["arch"], ["branch"])
  list.reset(true)
  await step(0)
  expect(titles()).toEqual(rows.map(s => s.title))
})

const archiveFilter = () => list.root.querySelector<HTMLButtonElement>(".session-archived-filter")!
const firstResult = () => list.root.querySelector<HTMLButtonElement>(".session-row button")!
const confirm = () => document.querySelector<HTMLButtonElement>("dialog .primary")!

it("归档浏览保留每个版本，普通搜索先列现有对话，归档内标题优先且不混入子代理和空白会话", async () => {
  api.sessions.mockResolvedValueOnce([
    ...rows,
    { ...rows[0], sessionId: "blank", blank: true },
    { ...rows[1], sessionId: "child", origin: "subagent" },
  ])
  await list.refresh()
  list.setReplyIndex(
    new ReplyIndex({
      forks: [{ parentSessionId: "branch", parentPromptSeq: 1, childSessionId: "arch", childPromptSeq: 1 }],
      recent: ["arch"],
    }),
  )
  list.organize(["arch"], ["old", "branch", "arch", "blank", "child", "missing"])
  expect(titles()).toEqual(["Plan"])
  expect(archiveFilter().textContent).toBe("已归档 · 3")
  const pending = search()
  type("plan")
  await step()
  pending.resolve({
    items: [
      { sessionId: "arch", snippet: "Plan token=exampleFixture" },
      { sessionId: "branch", snippet: "Plan B" },
      { sessionId: "blank", snippet: "blank" },
      { sessionId: "child", snippet: "child" },
    ],
  })
  await step(0)
  expect(titles()).toEqual(["Plan", "Ｆｉｌｅ PLAN", "设计文档", "Product"])
  expect(list.root.textContent).toContain("token=••••••")
  archiveFilter().click()
  expect(titles()).toEqual(["Ｆｉｌｅ PLAN", "设计文档", "Product"])
  expect(list.root.querySelector(".session-row .icon-button")).toBeNull()
  type("")
  expect(titles()).toEqual(["Ｆｉｌｅ PLAN", "Product", "设计文档"])
  list.organize([], rows.map(row => row.sessionId).concat("child", "blank"))
  expect(titles()).toEqual(rows.map(row => row.title))
  list.organize([], [])
  expect(titles()).toEqual([])
  archiveFilter().click()
  expect(archiveFilter().hidden).toBe(true)
})

it("从归档搜索结果按回车要求确认，主机确认恢复同一会话后才打开", async () => {
  list.organize([], ["arch"])
  type("设计")
  input.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true }))
  expect(document.querySelector("dialog")?.textContent).toContain("设计文档")
  document.querySelector("dialog")!.close()
  expect(api.unarchiveSession).not.toHaveBeenCalled()
  let finish!: () => void
  api.unarchiveSession.mockReturnValueOnce(
    new Promise<void>(done => {
      finish = done
    }),
  )
  firstResult().click()
  confirm().click()
  confirm().click()
  await step(0)
  expect(api.unarchiveSession).toHaveBeenCalledExactlyOnceWith("host", "arch")
  list.organize([], [])
  expect(open).not.toHaveBeenCalled()
  finish()
  await step(0)
  expect(open).toHaveBeenCalledExactlyOnceWith("arch")
  expect(document.querySelector("dialog")).toBeNull()
})

it("恢复未确认时保留错误，不打开、不泄露主机诊断", async () => {
  list.organize([], ["branch"])
  archiveFilter().click()
  api.unarchiveSession.mockRejectedValueOnce(new Error("private diagnostic"))
  firstResult().click()
  confirm().click()
  await step(0)
  expect(document.querySelector("dialog [role=alert]")?.textContent).toContain("无法确认对话是否已恢复")
  expect(document.body.textContent).not.toContain("private")
  expect(open).not.toHaveBeenCalled()
})

it("切换主机时不延迟发送恢复请求，也不使用前一个主机的迟到回执", async () => {
  let owner = 1
  let connect!: (value: string) => void
  api.promptConnection.mockReturnValueOnce(
    new Promise<string>(done => {
      connect = done
    }),
  )
  list.reset(true, new SessionArchive(() => owner === 1))
  await step(0)
  list.organize([], ["old"])
  archiveFilter().click()
  firstResult().click()
  confirm().click()
  owner++
  connect("previous")
  await step(0)
  expect(api.unarchiveSession).not.toHaveBeenCalled()
  list.reset(true, new SessionArchive(() => owner === 2))
  await step(0)
  list.organize([], ["old"])
  archiveFilter().click()
  let finish!: () => void
  api.unarchiveSession.mockReturnValueOnce(
    new Promise<void>(done => {
      finish = done
    }),
  )
  firstResult().click()
  confirm().click()
  await step(0)
  expect(api.unarchiveSession).toHaveBeenCalledExactlyOnceWith("host", "old")
  owner++
  finish()
  await step(0)
  expect(open).not.toHaveBeenCalled()
})
