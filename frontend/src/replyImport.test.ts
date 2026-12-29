// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { ReplyStore } from "./replyStore"
import { SessionList } from "./sessions"

const api = vi.hoisted(() => ({
  loadSessionFolders: vi.fn(),
  loadWorkspaceSelection: vi.fn(),
  previewLegacyReplyVersions: vi.fn(),
  applyLegacyReplyVersions: vi.fn(),
  promptConnection: vi.fn(),
  replyVersions: vi.fn(),
  onReplyVersions: vi.fn(),
  sessions: vi.fn(),
}))
vi.mock("./api", () => ({ api, subscribe: () => () => {} }))

const preview = { previewId: "hidden-plan", forks: 2, skipped: 1 }
const folder = { id: "one", name: "One", sessionIds: ["a"], collapsed: false }
const fork = { parentSessionId: "a", parentPromptSeq: 3, childSessionId: "b", childPromptSeq: 4 }
const get = (selector: string) => document.querySelector<HTMLButtonElement>(selector)!
const choose = () => get(".reply-import-preview .actions button")
const confirm = () => get(".reply-import-preview .primary")
const manage = () => get(".session-folder-manage").click()
const recover = vi.fn(() => document.createElement("dialog"))
let list: SessionList
let replies: ReplyStore
async function start(canImport = true) {
  api.loadSessionFolders.mockResolvedValue({ scope: "active", folders: [folder], canImport })
  list.reset(true)
  await list.refresh()
  replies.reset(true)
  await vi.waitFor(() => expect(api.replyVersions).toHaveBeenCalledOnce())
  manage()
}
async function open() {
  await start()
  expect(get(".folder-import")).toBeNull()
  get(".reply-import").click()
  expect(api.previewLegacyReplyVersions).not.toHaveBeenCalled()
  choose().click()
}

beforeEach(() => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
  api.loadWorkspaceSelection.mockResolvedValue({ scope: "active", workspaceId: "" })
  api.sessions.mockResolvedValue([
    { sessionId: "a", title: "A", updatedAt: 1 },
    { sessionId: "b", title: "B", updatedAt: 2 },
  ])
  api.promptConnection.mockResolvedValue("conn")
  api.replyVersions.mockResolvedValue({ forks: [] })
  api.previewLegacyReplyVersions.mockResolvedValue(preview)
  list = new SessionList(vi.fn(), vi.fn(), vi.fn(), undefined, recover)
  replies = new ReplyStore(index => list.setReplyIndex(index))
  const notice = document.createElement("div")
  notice.id = "notice"
  document.body.replaceChildren(list.root, notice)
})
afterEach(() => {
  replies.reset(false)
  list.reset(false)
  document.body.replaceChildren()
  vi.resetAllMocks()
})

it("offers draft recovery even when folders have already been saved", async () => {
  await start()
  get(".draft-import").click()
  expect(recover).toHaveBeenCalledExactlyOnceWith("active")
})

it("imports independently of existing folders and refreshes the active reply index", async () => {
  await open()
  expect(api.previewLegacyReplyVersions).toHaveBeenCalledExactlyOnceWith("active")
  expect(api.applyLegacyReplyVersions).not.toHaveBeenCalled()
  const text = get(".reply-import-preview").textContent
  expect(text).toContain("已核实 2 条版本关系，跳过 1 条")
  expect(text).not.toContain(preview.previewId)
  let finish!: () => void
  api.applyLegacyReplyVersions.mockReturnValue(new Promise<void>(resolve => (finish = resolve)))
  confirm().click()
  confirm().click()
  expect(api.applyLegacyReplyVersions).toHaveBeenCalledExactlyOnceWith("active", preview.previewId)
  expect(get(".reply-import-preview header button").disabled).toBe(true)
  api.replyVersions.mockResolvedValue({ forks: [fork], recent: ["b"] })
  api.onReplyVersions.mock.calls[0][0]("conn")
  finish()
  await vi.waitFor(() => expect(get(".reply-import-preview")).toBeNull())
  expect(replies.index.selectionFor("b", 4)?.index).toBe(1)
  expect(get("#notice").textContent).toContain("已导入并核对")
  manage()
  expect(get(".reply-import")).toBeNull()
})

it("does not offer imports on connections without a verifiable legacy identity", async () => {
  await start(false)
  expect(get(".reply-import")).toBeNull()
})

it("drops replaced previews, empty results, and late picker replies after disconnect", async () => {
  await open()
  const stale = confirm()
  api.previewLegacyReplyVersions.mockResolvedValueOnce({ previewId: "", forks: 0, skipped: 4 })
  choose().click()
  await vi.waitFor(() => expect(get(".reply-import-preview").textContent).toContain("跳过 4 条"))
  stale.click()
  expect(confirm()).toBeNull()
  let finish!: (value: unknown) => void
  api.previewLegacyReplyVersions.mockReturnValueOnce(new Promise(resolve => (finish = resolve)))
  choose().click()
  list.reset(false)
  finish(preview)
  await Promise.resolve()
  expect(get(".reply-import-preview")).toBeNull()
  expect(api.applyLegacyReplyVersions).not.toHaveBeenCalled()
})

it("hides unknown details and requires another preview after a rejected write", async () => {
  api.previewLegacyReplyVersions.mockRejectedValueOnce(new Error("private path"))
  await open()
  expect(document.body.textContent).not.toContain("private path")
  choose().click()
  await vi.waitFor(() => expect(confirm()).toBeTruthy())
  api.applyLegacyReplyVersions.mockRejectedValueOnce(new Error("reply-import/unconfirmed private path"))
  confirm().click()
  await vi.waitFor(() => expect(confirm()).toBeNull())
  expect(document.body.textContent).toContain("请重新连接后查看回答版本")
  expect(document.body.textContent).not.toContain("private path")
})
