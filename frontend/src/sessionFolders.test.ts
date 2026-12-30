// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { SessionArchive } from "./sessionArchive"
import { SessionList } from "./sessions"
import { ReplyIndex } from "./replyIndex"
import { membership, SessionFolders } from "./sessionFolders"

const api = vi.hoisted(() => ({
  loadSessionFolders: vi.fn(),
  saveSessionFolders: vi.fn(),
  loadWorkspaceSelection: vi.fn(),
  sessions: vi.fn(),
  promptConnection: async () => "primary",
  canDelete: vi.fn(),
  delete: vi.fn(),
}))
vi.mock("./api", () => ({
  api,
  subscribe: (_method: string, _args: unknown, next: (event: object) => void) => {
    queueMicrotask(() => next({ type: "ready" }))
    return () => {}
  },
}))

const folder = (id: string, ...sessionIds: string[]) => ({
  id,
  name: id,
  sessionIds,
  tint: null,
  emoji: "",
  collapsed: false,
})
const row = (id: string, updatedAt = 1) => ({ sessionId: id, title: id, updatedAt, running: id === "branch" })
const versions = new ReplyIndex({
  forks: [{ parentSessionId: "root", parentPromptSeq: 3, childSessionId: "branch", childPromptSeq: 3 }],
  recent: ["branch"],
})
const saved = {
  scope: "primary",
  folders: [folder("Ideas", "branch", "quiet"), folder("Archive", "root", "later"), folder("Empty")],
}
const actions = () =>
  [...list.root.querySelectorAll(".session-list > :is(.session-folder-heading,.session-row)")].map(
    node => node.textContent,
  )
const click = (selector: string) => document.querySelector<HTMLButtonElement>(selector)!.click()
let list: SessionList

beforeEach(async () => {
  api.loadSessionFolders.mockResolvedValue(saved)
  api.loadWorkspaceSelection.mockResolvedValue({ workspaceId: "", scope: "primary" })
  api.sessions.mockResolvedValue([
    row("root", 6),
    row("branch", 5),
    row("later", 8),
    row("quiet", 3),
    row("first", 2),
    row("last"),
  ])
  list = new SessionList(vi.fn(), vi.fn(), vi.fn())
  document.body.replaceChildren(list.root)
  list.reset(true)
  list.setReplyIndex(versions)
  list.organize(["root", "first"], [])
  await list.refresh()
})

afterEach(() => {
  list.reset(false)
  vi.resetAllMocks()
})

it("keeps the original assignment, pins within the folder, and bypasses collapsed groups for filters and search", async () => {
  expect(actions()).toEqual(["first", "Ideas1", "quiet", "Archive2", "branch", "later", "Empty0", "last"])
  const toggle = list.root.querySelectorAll<HTMLButtonElement>(".session-folder-toggle")[1]
  toggle.focus()
  toggle.click()
  expect(document.activeElement?.getAttribute("aria-expanded")).toBe("false")
  expect(actions()).not.toContain("branch")
  click(".session-running-filter")
  expect(actions()).toEqual(["branch"])
  click(".session-running-filter")
  const search = list.root.querySelector<HTMLInputElement>(".session-search input")!
  search.value = "root"
  search.dispatchEvent(new Event("input"))
  expect(actions()).toEqual(["root"])
  search.value = ""
  search.dispatchEvent(new Event("input"))
  expect(actions()).not.toContain("root")
  await list.folders!.flush()
  expect(api.saveSessionFolders.mock.lastCall![0].folders[1].collapsed).toBe(true)
})

it("keeps archived and hidden assignments even on partial workspace reads", async () => {
  list.workspace.members = new Set(["branch", "later"])
  list.organize([], ["branch"])
  expect(actions()).toEqual(["Archive1", "later"])
  api.sessions.mockResolvedValueOnce([row("later")])
  await list.refresh()
  expect(actions()).toEqual(["Archive1", "later"])
  await list.refresh()
  list.organize([], [])
  expect(actions()).toEqual(["Archive2", "later", "branch"])
  expect(api.saveSessionFolders).not.toHaveBeenCalled()
})

it("moves existing physical ids together, uses a displayed branch for first assignment and unfiles without deleting", async () => {
  const state = list.folders!
  const group = (id: string) => versions.drawerGroupId(id)
  const index = membership(state.folders, group)
  expect(index.targets("branch")).toEqual(["branch", "root"])
  state.change({ kind: "assign", id: "Empty" }, index.targets("branch"))
  expect(state.folders.map(f => f.sessionIds)).toEqual([["quiet"], ["later"], ["branch", "root"]])
  state.change({ kind: "delete", id: "Empty" })
  expect(membership(state.folders, group).targets("branch")).toEqual(["branch"])
  state.change({ kind: "create", name: "Travel", tint: 1, emoji: "" }, ["branch"])
  state.change({ kind: "edit", id: "Ideas", name: "Books", tint: null, emoji: "📚" })
  state.change({ kind: "move", id: "Ideas", delta: -1 })
  await state.flush()
  expect(api.saveSessionFolders).toHaveBeenCalledExactlyOnceWith({
    scope: "primary",
    sort: "activity",
    folders: [
      expect.objectContaining({ name: "Books", emoji: "📚" }),
      expect.objectContaining({ name: "Travel", sessionIds: ["branch"] }),
      folder("Archive", "later"),
    ],
  })
  expect(api.delete).not.toHaveBeenCalled()
})

it("serializes writes and reports a failed save until the next complete snapshot succeeds", async () => {
  const state = list.folders!
  let fail!: () => void
  api.saveSessionFolders.mockReturnValueOnce(
    new Promise((_, reject) => {
      fail = reject
    }),
  )
  state.toggle("Archive")
  await Promise.resolve()
  const first = state.flush()
  state.removeSession("root")
  expect(api.saveSessionFolders).toHaveBeenCalledTimes(1)
  fail()
  await first
  expect(list.root.textContent).toContain("未能保存文件夹")
  await state.flush()
  expect(list.root.textContent).not.toContain("未能保存文件夹")
  const second = api.saveSessionFolders.mock.lastCall![0]
  expect(second.folders[1]).toEqual({ ...folder("Archive", "later"), collapsed: true })
  expect(second.folders[0]).toEqual(saved.folders[0])
})

it("applies host-confirmed deletions that arrive before the keyring opens", async () => {
  const folders = new SessionFolders(vi.fn())
  void folders.load()
  folders.removeSession("branch")
  await folders.flush()
  expect(api.saveSessionFolders.mock.lastCall![0].folders[0].sessionIds).toEqual(["quiet"])
})

it("does not replace a new Host with a late read or save over an unreadable private archive", async () => {
  let finish!: (data: typeof saved) => void
  api.loadSessionFolders
    .mockReturnValueOnce(
      new Promise(resolve => {
        finish = resolve
      }),
    )
    .mockRejectedValueOnce(new Error("vault/unavailable"))
  list.reset(true)
  expect(list.root.querySelector<HTMLElement>(".session-folder-manage")!.hidden).toBe(true)
  list.reset(true)
  await list.refresh()
  finish(saved)
  await Promise.resolve()
  expect(list.folders!.folders).toEqual([])
  list.folders!.change({ kind: "create", name: "Local", emoji: "", tint: 0 })
  expect(list.root.textContent).toContain("未能保存文件夹")
  await list.folders!.flush()
  expect(api.saveSessionFolders).not.toHaveBeenCalled()
})

it("removes only the deleted version after Host confirmation, never on a rejected request", async () => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
  document.body.append(Object.assign(document.createElement("div"), { id: "notice" }))
  api.canDelete.mockResolvedValue(true)
  api.delete.mockResolvedValueOnce("writer-held").mockResolvedValueOnce("deleted")
  api.sessions.mockResolvedValue([row("root"), { ...row("branch"), running: false }])
  list.reset(true, new SessionArchive(() => true))
  list.setReplyIndex(versions)
  await list.refresh()
  click('.session-row button[aria-label="管理对话 · branch"]')
  await vi.waitFor(() => expect(document.querySelector(".session-form .session-delete:enabled")).not.toBeNull())
  click(".session-delete")
  click(".session-delete-review .danger")
  await vi.waitFor(() =>
    expect(document.querySelector(".session-delete-review .problem")?.textContent).toContain("writer-held"),
  )
  expect(api.saveSessionFolders).not.toHaveBeenCalled()
  click(".session-delete-review .primary")
  click(".session-delete")
  click(".session-delete-review .danger")
  await vi.waitFor(() => expect(api.saveSessionFolders).toHaveBeenCalledOnce())
  expect(api.delete).toHaveBeenLastCalledWith("primary", "branch")
  const update = api.saveSessionFolders.mock.lastCall![0]
  expect(update.folders[0].sessionIds).toEqual(["quiet"])
  expect(update.folders[1].sessionIds).toEqual(["root", "later"])
  expect([...list.sessionIDs]).toEqual(["root"])
})
