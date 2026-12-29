// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { SessionList } from "./sessions"

const api = vi.hoisted(() => ({
  sessions: vi.fn(),
  loadSessionFolders: vi.fn(),
  loadSessionSeen: vi.fn(),
  saveSessionSeen: vi.fn(),
  loadWorkspaceSelection: vi.fn(),
  previewLegacyUnread: vi.fn(),
  applyLegacyUnread: vi.fn(),
}))
vi.mock("./api", () => ({ api, subscribe: () => () => {} }))

const preview = { previewId: "private-plan", unread: 1 }
const pages = [
  { sessionId: "a", title: "Old", updatedAt: 20 },
  { sessionId: "b", title: "Viewed", updatedAt: 30 },
  { sessionId: "c", title: "New", updatedAt: 40 },
]
const saved = { scope: "current", baseline: 30, seen: { b: 30 } }
const button = (selector: string) => document.querySelector<HTMLButtonElement>(selector)!
const step = () => new Promise<void>(resolve => setTimeout(resolve, 0))
const count = () => list.root.querySelectorAll(".dot.unread").length
const choose = () => button(".unread-import-preview .actions button")
const confirm = () => button(".unread-import-preview .primary")
let list: SessionList

async function manage(canImport = true) {
  api.loadSessionFolders.mockResolvedValue({ scope: "current", canImport, folders: [] })
  list.reset(true)
  await list.refresh()
  await step()
  button(".session-folder-manage").click()
}

async function previewUnread() {
  await manage()
  button(".unread-import").click()
  choose().click()
  await step()
}

beforeEach(() => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
  api.loadWorkspaceSelection.mockResolvedValue({ scope: "current", workspaceId: "" })
  api.loadSessionSeen.mockResolvedValue(saved)
  api.sessions.mockResolvedValue(pages)
  api.previewLegacyUnread.mockResolvedValue(preview)
  api.applyLegacyUnread.mockResolvedValue({ a: 10 })
  list = new SessionList(vi.fn(), vi.fn(), vi.fn())
  document.body.innerHTML = '<div id="notice"></div>'
  document.body.append(list.root)
})

afterEach(() => {
  list.reset(false)
  vi.resetAllMocks()
})

it("确认后补回未读点，保留新消息和本机阅读时间", async () => {
  await previewUnread()
  expect(count()).toBe(1)
  expect(api.previewLegacyUnread).toHaveBeenCalledExactlyOnceWith("current")
  expect(document.body.textContent).toContain("可恢复 1 个对话的未读标记")
  expect(document.body.textContent).not.toContain(preview.previewId)
  expect(api.applyLegacyUnread).not.toHaveBeenCalled()
  confirm().click()
  confirm().click()
  await step()
  expect(api.applyLegacyUnread).toHaveBeenCalledExactlyOnceWith("current", preview.previewId)
  expect(count()).toBe(2)
  expect(button(".session-unread-filter").textContent).toContain("2")
  expect(api.saveSessionSeen).not.toHaveBeenCalled()
  list.setVisible(true)
  list.select("c")
  await step()
  expect(api.saveSessionSeen).toHaveBeenCalledExactlyOnceWith({ ...saved, seen: { a: 10, b: 30, c: 40 } })
})

it("确认期间查看的对话优先，随后写入的完整快照保留其余恢复结果", async () => {
  api.previewLegacyUnread.mockResolvedValueOnce({ ...preview, unread: 2 })
  api.sessions.mockResolvedValue([...pages, { sessionId: "d", title: "Later", updatedAt: 22 }])
  let finish!: (marks: Record<string, number>) => void
  api.applyLegacyUnread.mockReturnValueOnce(new Promise(resolve => (finish = resolve)))
  await previewUnread()
  confirm().click()
  await step()
  list.setVisible(true)
  list.select("a")
  list.select("")
  expect(api.saveSessionSeen).not.toHaveBeenCalled()
  finish({ a: 10, d: 15 })
  await step()
  expect(count()).toBe(2)
  expect(api.saveSessionSeen).toHaveBeenCalledExactlyOnceWith({ ...saved, seen: { a: 20, b: 30, d: 15 } })
})

it("只有身份可核实且有当前主机同步基线时才提供恢复", async () => {
  await manage(false)
  expect(button(".unread-import")).toBeNull()
  api.loadSessionSeen.mockResolvedValueOnce({ ...saved, scope: "another" })
  await manage()
  expect(button(".unread-import")).toBeNull()
  api.loadSessionSeen.mockResolvedValueOnce({ ...saved, baseline: null })
  api.sessions.mockResolvedValueOnce([])
  await manage()
  expect(button(".unread-import")).toBeNull()
})

it("没有候选项或无法核对回读时保留原状态，隐藏诊断详情", async () => {
  api.previewLegacyUnread.mockResolvedValueOnce({ previewId: "", unread: 0 })
  await previewUnread()
  expect(confirm()).toBeNull()
  expect(document.body.textContent).toContain("可恢复 0 个对话")
  choose().click()
  await step()
  api.applyLegacyUnread.mockRejectedValueOnce(new Error("unread-import/unconfirmed private"))
  confirm().click()
  await step()
  expect(confirm()).toBeNull()
  expect(document.body.textContent).toContain("请重新连接后查看未读对话")
  expect(document.body.textContent).not.toContain("private")
  expect(count()).toBe(1)
})

it("切换主机后不展示旧连接的恢复回执", async () => {
  let finish!: (marks: Record<string, number>) => void
  api.applyLegacyUnread.mockReturnValueOnce(new Promise(resolve => (finish = resolve)))
  await previewUnread()
  confirm().click()
  await step()
  list.reset(false)
  api.loadSessionSeen.mockResolvedValueOnce({ scope: "other", baseline: 40, seen: {} })
  list.reset(true)
  await list.refresh()
  finish({ a: 10 })
  await step()
  expect(document.querySelector("dialog")).toBeNull()
  expect(button("#notice").textContent).toBe("")
  expect(count()).toBe(0)
  expect(api.saveSessionSeen).not.toHaveBeenCalled()
})
