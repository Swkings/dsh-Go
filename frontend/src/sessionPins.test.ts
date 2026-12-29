// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { applyLanguage, languages, tr } from "./i18n"
import { ReplyIndex } from "./replyIndex"
import { SessionArchive } from "./sessionArchive"
import { SessionList } from "./sessions"
import { WorkspaceFeed } from "./workspaceFeed"

const api = vi.hoisted(() => ({
  promptConnection: vi.fn(),
  setSessionsPinned: vi.fn(),
  canDelete: vi.fn(),
  sessions: vi.fn(),
  loadSessionFolders: vi.fn(),
  saveSessionFolders: vi.fn(),
  loadWorkspaceSelection: vi.fn(),
}))
const subscribe = vi.hoisted(() => vi.fn())
vi.mock("./api", () => ({ api, subscribe }))
let list: SessionList
let feed: WorkspaceFeed
let owner: SessionArchive
let connected: boolean
const row = (sessionId: string, updatedAt: number) => ({ sessionId, title: sessionId, updatedAt })
const q = <T extends HTMLElement = HTMLButtonElement>(selector: string) =>
  document.querySelector<T>(selector)!
const notice = () => q("#notice").textContent
const pin = () => q("dialog .session-pin")
const bulk = () => {
  q(".session-folder-manage").click()
  q(".folder-bulk").click()
}
const checks = () => [...document.querySelectorAll<HTMLInputElement>(".folder-checks input")]
const edit = (name: string) => q('.session-row button[aria-label="管理对话 · ' + name + '"]').click()
const push = (frame: unknown) => subscribe.mock.calls.find(([name]) => name === "workspace/follow")![2](frame)
const baseline = (...pins: string[]) =>
  push({ type: "baseline", value: { items: [], pinnedSessionIds: pins, archivedSessionIds: ["archived"] } })
const settle = () => vi.advanceTimersByTimeAsync(0)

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
  subscribe.mockImplementation(() => vi.fn())
  api.promptConnection.mockResolvedValue("host-a")
  api.loadSessionFolders.mockResolvedValue({
    scope: "host-a",
    folders: [{ id: "hidden", name: "filed", sessionIds: ["child"], collapsed: true }],
  })
  api.loadWorkspaceSelection.mockResolvedValue({ scope: "host-a", workspaceId: "" })
  api.sessions.mockResolvedValue([
    row("root", 6),
    row("branch", 5),
    row("plain", 4),
    row("other", 3),
    row("child", 2),
    row("archived", 1),
  ])
  owner = new SessionArchive(() => connected)
  list = new SessionList(vi.fn(), vi.fn(), vi.fn())
  feed = new WorkspaceFeed((pins, archived) => list.organize(pins, archived))
  document.body.innerHTML = '<div id="notice"></div>'
  document.body.append(list.root)
  list.reset(true, owner)
  list.setReplyIndex(
    new ReplyIndex({
      forks: [{ parentSessionId: "root", childSessionId: "branch", parentPromptSeq: 1, childPromptSeq: 1 }],
      recent: ["branch"],
    }),
  )
  feed.reset(true, owner)
  await list.refresh()
})

afterEach(async () => {
  list.reset(false)
  feed.reset(false)
  document.body.replaceChildren()
  vi.useRealTimers()
  vi.resetAllMocks()
  await applyLanguage("zh")
})

it("只对已加载的主机显示入口，单个代表对话会取消同组原来置顶的全部版本", async () => {
  edit("branch")
  expect(pin()).toBeNull()
  q<HTMLDialogElement>("dialog").close()
  baseline("root", "branch", "plain")
  edit("branch")
  expect(pin().textContent).toBe("取消置顶")
  api.setSessionsPinned.mockResolvedValue(2)
  pin().click()
  await settle()
  expect(api.setSessionsPinned).toHaveBeenCalledExactlyOnceWith("host-a", ["root", "branch"], false)
  expect(notice()).toBe("已取消置顶 2 个对话")
  // A service reply must not overwrite a later registry event.
  expect(feed.pinned).toEqual(["root", "branch", "plain"])
  push({ type: "pinned", pinnedSessionIds: ["plain"] })
  edit("branch")
  expect(pin().textContent).toBe("置顶")
  push({ type: "pinned", pinnedSessionIds: ["root"] })
  pin().click()
  await settle()
  expect(api.setSessionsPinned).toHaveBeenCalledOnce()
  expect(notice()).toContain("请重新选择")
})

it("批量只选择可见版本组，混合时仅补未置顶项，主机部分确认不重试且不改文件夹", async () => {
  baseline("root")
  bulk()
  expect(q(".folder-selection h2").textContent).toBe("批量管理对话")
  expect(pin().disabled).toBe(true)
  expect(checks()).toHaveLength(3)
  expect(q(".folder-checks label small").textContent).toBe("已置顶")
  checks()[0].click()
  expect(pin().textContent).toBe("取消置顶")
  q(".folder-select-all").click()
  expect(pin().textContent).toBe("置顶")
  let finish!: (count: number) => void
  api.setSessionsPinned.mockReturnValueOnce(new Promise(resolve => (finish = resolve)))
  pin().click()
  pin().click()
  await settle()
  expect(api.setSessionsPinned).toHaveBeenCalledExactlyOnceWith("host-a", ["plain", "other"], true)
  expect(q(".folder-selection .primary").disabled).toBe(true)
  push({ type: "pinned", pinnedSessionIds: ["other", "root"] })
  expect(pin().disabled).toBe(true)
  finish(1)
  await settle()
  expect(q(".folder-selection")).toBeNull()
  expect(notice()).toBe("置顶设置已确认 1 项，1 项未确认。请核对列表。")
  expect(api.saveSessionFolders).not.toHaveBeenCalled()
})

it("全选后实时跟随置顶和归档，即使排序不变也重算操作", async () => {
  baseline()
  bulk()
  checks()[2].click()
  q(".folder-select-all").click()
  expect(pin().textContent).toBe("置顶")
  push({ type: "pinned", pinnedSessionIds: ["root", "plain", "other"] })
  expect(pin().textContent).toBe("取消置顶")
  push({ type: "archived", archivedSessionIds: ["archived", "plain"] })
  api.setSessionsPinned.mockResolvedValue(2)
  pin().click()
  await settle()
  expect(api.setSessionsPinned).toHaveBeenCalledExactlyOnceWith("host-a", ["root", "other"], false)
})

it("持有的回执不能结束同一主机的新选择或在换主机后通知", async () => {
  baseline()
  for (const keep of [true, false]) {
    bulk()
    q(".folder-select-all").click()
    let finish!: (n: number) => void
    api.setSessionsPinned.mockReturnValueOnce(new Promise(resolve => (finish = resolve)))
    pin().click()
    await settle()
    q<HTMLDialogElement>(".folder-selection").close()
    bulk()
    checks()[0].click()
    connected = keep
    finish(3)
    await settle()
    expect(checks()[0].checked).toBe(true)
    expect(notice()).toBe("")
    q<HTMLDialogElement>(".folder-selection").close()
  }
})

it("延迟读取代次和工作区断开时都不越过主机边界", async () => {
  let release!: (value: string) => void
  api.promptConnection.mockReturnValueOnce(new Promise(resolve => (release = resolve)))
  const pending = new SessionArchive(() => connected)
  pending.pins.sync([])
  const done = pending.pins.action(["plain"])!.run(() => true)
  connected = false
  release("other")
  expect(await done).toBeUndefined()
  connected = true
  baseline()
  const earlier = owner.pins.action(["plain"])!
  subscribe.mock.calls.find(([name]) => name === "workspace/follow")![3]("private details")
  expect(owner.pins.action(["plain"])).toBeUndefined()
  expect(await earlier.run(() => true)).toContain("重新选择")
  expect(api.setSessionsPinned).not.toHaveBeenCalled()
})

it("六语显示已确认结果和未知结果，不外显主机错误", async () => {
  baseline()
  for (const code of Object.keys(languages)) {
    await applyLanguage(code)
    const action = owner.pins.action(["plain"])!
    expect(action.label).toBe(tr("置顶"))
    api.setSessionsPinned.mockResolvedValueOnce(1)
    expect(await action.run(() => true)).toBe(tr("已置顶 {0} 个对话", 1))
    api.setSessionsPinned.mockRejectedValueOnce(new Error("private details"))
    expect(await action.run(() => true)).toBe(tr("置顶设置已确认 {0} 项，{1} 项未确认。请核对列表。", 0, 1))
  }
})
