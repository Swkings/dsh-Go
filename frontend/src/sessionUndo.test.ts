// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { applyLanguage, languages, tr } from "./i18n"
import { ReplyIndex } from "./replyIndex"
import { SessionArchive } from "./sessionArchive"
import { SessionList } from "./sessions"
import { WorkspaceFeed } from "./workspaceFeed"

const api = vi.hoisted(() => ({
  archiveSessions: vi.fn(),
  unarchiveSession: vi.fn(),
  promptConnection: vi.fn(),
  sessions: vi.fn(),
  loadSessionFolders: vi.fn(),
  canDelete: vi.fn(),
}))
const subscribe = vi.hoisted(() => vi.fn())
vi.mock("./api", () => ({ api, subscribe }))
let list: SessionList
let feed: WorkspaceFeed
let connected: boolean
const q = <T extends HTMLElement = HTMLButtonElement>(selector: string) =>
  document.querySelector<T>(selector)!
const menu = (id: string) => q('.session-row button[aria-label="管理对话 · ' + id + '"]')
const archive = (id: string) => {
  menu(id).click()
  q("dialog .session-archive").click()
}
const undo = () => q(".session-archive-undo button")
const push = (method: string, data: object) =>
  subscribe.mock.calls.find(([name]) => name === method)![2](data)
const archived = (...ids: string[]) => push("workspace/follow", { type: "archived", archivedSessionIds: ids })
const next = (ms = 0) => vi.advanceTimersByTimeAsync(ms)

beforeEach(async () => {
  vi.useFakeTimers()
  connected = true
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
  document.body.innerHTML = '<div id="notice"></div>'
  api.promptConnection.mockResolvedValue("host")
  api.loadSessionFolders.mockResolvedValue({ scope: "host", folders: [] })
  api.sessions.mockResolvedValue([
    { sessionId: "a", title: "a", updatedAt: 4, running: true },
    { sessionId: "b", title: "b", updatedAt: 3 },
    { sessionId: "root", title: "root", updatedAt: 2 },
    { sessionId: "old", title: "old", updatedAt: 1 },
    { sessionId: "blank", title: "", updatedAt: 0, blank: true },
    { sessionId: "child", title: "child", updatedAt: 0, origin: "subagent" },
  ])
  subscribe.mockImplementation(() => vi.fn())
  const owner = new SessionArchive(() => connected)
  list = new SessionList(id => list.select(id), vi.fn(), vi.fn())
  document.body.append(list.root)
  list.reset(true, owner)
  list.setReplyIndex(
    new ReplyIndex({
      forks: [{ parentSessionId: "root", childSessionId: "a", parentPromptSeq: 1, childPromptSeq: 1 }],
      recent: ["a"],
    }),
  )
  feed = new WorkspaceFeed((pins, ids) => list.organize(pins, ids))
  feed.reset(true, owner)
  push("workspace/follow", { type: "baseline", value: { items: [], archivedSessionIds: ["old"] } })
  push("sessions", { type: "ready", scope: "first" })
  await next()
})

afterEach(async () => {
  list.reset(false)
  feed.reset(false)
  document.body.replaceChildren()
  vi.useRealTimers()
  vi.restoreAllMocks()
  vi.resetAllMocks()
  await applyLanguage("zh")
})

it("归档代表版本后仍可查看旧版本，4 秒前撤销只恢复原选择，不向主机写入", async () => {
  list.select("a")
  archive("a")
  expect(menu("a")).toBeNull()
  expect(menu("root")).not.toBeNull()
  expect(list.current).toBeUndefined()
  expect(q(".session-archive-undo").textContent).toContain("停止运行中的任务")
  await next(3999)
  undo().click()
  expect(list.current?.sessionId).toBe("a")
  expect(menu("root")).toBeNull()
  await next(4000)
  expect(api.archiveSessions).not.toHaveBeenCalled()
  expect(api.unarchiveSession).not.toHaveBeenCalled()
})

it("撤销不覆盖再次选择新对话或其他对话的意图", () => {
  for (const choice of ["", "b"]) {
    list.select("a")
    archive("a")
    list.select(choice)
    undo().click()
    expect(list.current?.sessionId ?? "").toBe(choice)
  }
})

it("批量仅提交可见的真实会话，部分失败恢复未确认的当前对话", async () => {
  list.select("b")
  q(".session-folder-manage").click()
  q(".folder-bulk").click()
  const submit = q("dialog .session-archive")
  expect(submit.disabled).toBe(true)
  q(".folder-select-all").click()
  expect(submit.textContent).toBe("归档并停止运行中的任务")
  api.archiveSessions.mockResolvedValueOnce(["a"])
  submit.click()
  expect(undo()).not.toBeNull()
  await next(3999)
  expect(api.archiveSessions).not.toHaveBeenCalled()
  await next(1)
  expect(api.archiveSessions).toHaveBeenCalledExactlyOnceWith("host", "first", ["a", "b"])
  expect(list.current?.sessionId).toBe("b")
  expect(menu("a")).toBeNull()
  expect(menu("b")).not.toBeNull()
  expect(q("#notice").textContent).toBe("已确认归档 1 个，1 个未确认。请核对列表。")
  archived("old")
  expect(menu("a")).not.toBeNull()
})

it("过期选择不挤掉撤销，有效替换立即提交旧操作，迟到失败不关闭新撤销条", async () => {
  let finish!: (ids: string[]) => void
  api.archiveSessions.mockReturnValueOnce(new Promise(resolve => (finish = resolve)))
  archive("a")
  const first = undo()
  menu("b").click()
  archived("old", "b")
  q("dialog .session-archive").click()
  await next()
  expect(api.archiveSessions).not.toHaveBeenCalled()
  expect(undo()).toBe(first)
  archived("old")
  archive("b")
  await next()
  expect(api.archiveSessions).toHaveBeenCalledExactlyOnceWith("host", "first", ["a"])
  finish([])
  await next()
  expect(menu("a")).not.toBeNull()
  first.click()
  undo().click()
  await next(4000)
  expect(api.archiveSessions).toHaveBeenCalledTimes(1)
  expect(menu("b")).not.toBeNull()
})

it("页面隐藏立即提交一次，已有新工作区快照时不采用迟到的归档回执", async () => {
  let finish!: (ids: string[]) => void
  api.archiveSessions.mockReturnValueOnce(new Promise(resolve => (finish = resolve)))
  archive("a")
  vi.spyOn(document, "hidden", "get").mockReturnValue(true)
  document.dispatchEvent(new Event("visibilitychange"))
  window.dispatchEvent(new Event("pagehide"))
  await next()
  expect(undo()).toBeNull()
  archived("old", "a")
  archived("old")
  finish(["a"])
  await next(5000)
  expect(menu("a")).not.toBeNull()
  expect(api.archiveSessions).toHaveBeenCalledExactlyOnceWith("host", "first", ["a"])
})

it("跳过已由主机归档的行，连接代次改变使旧弹窗和等待中的操作失效", async () => {
  archive("a")
  archived("old", "a")
  await next(4000)
  archived("old")
  menu("b").click()
  push("sessions", { type: "ready", scope: "second" })
  await next()
  q("dialog .session-archive").click()
  expect(undo()).toBeNull()
  archive("b")
  push("sessions", { type: "ready", scope: "third" })
  await next(4000)
  expect(menu("b")).not.toBeNull()
  archive("a")
  list.suspendSearch()
  list.resumeSearch()
  await next(4000)
  expect(undo()).toBeNull()
  expect(api.archiveSessions).not.toHaveBeenCalled()
})

it("新主机不接收旧动作，迟到的失败不抢回选中项或显示原始错误", async () => {
  let reject!: (error: Error) => void
  api.archiveSessions.mockReturnValueOnce(new Promise((_, failed) => (reject = failed)))
  list.select("a")
  archive("a")
  await next(4000)
  connected = false
  list.reset(false)
  reject(new Error("private details"))
  await next()
  expect(q("#notice").textContent).toBe("")
  expect(list.current).toBeUndefined()
})

it("六语明确停止任务并说明撤销期限，写入未确认时不重试", async () => {
  for (const code of Object.keys(languages)) {
    await applyLanguage(code)
    list.relabel()
    q('.session-row button[aria-label="' + tr("管理对话 · {0}", "a") + '"]').click()
    const action = q("dialog .session-archive")
    expect(action.textContent).toBe(tr("归档并停止运行中的任务"))
    api.archiveSessions.mockRejectedValueOnce(new Error("private details"))
    action.click()
    expect(q(".session-archive-undo").textContent).toContain("4")
    await next(4000)
    expect(q("#notice").textContent).toBe(tr("已确认归档 {0} 个，{1} 个未确认。请核对列表。", 0, 1))
  }
  expect(api.archiveSessions).toHaveBeenCalledTimes(Object.keys(languages).length)
})
