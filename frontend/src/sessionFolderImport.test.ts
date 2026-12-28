// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { SessionList } from "./sessions"

const api = vi.hoisted(() => ({
  loadSessionFolders: vi.fn(),
  saveSessionFolders: vi.fn(),
  previewLegacySessionFolders: vi.fn(),
  applyLegacySessionFolders: vi.fn(),
  loadWorkspaceSelection: vi.fn(),
  sessions: vi.fn(),
}))
vi.mock("./api", () => ({ api, subscribe: () => () => {} }))

const empty = { scope: "main", sort: "activity", folders: [], canImport: true }
const group = { id: "one", name: "One", sessionIds: ["a"], collapsed: false }
const stored = { ...empty, folders: [group] }
const preview = { previewId: "hidden-id", folders: 1, sessions: 1, skipped: 4, masked: 1, sort: "created" }
let list: SessionList
const get = (selector: string) => document.querySelector<HTMLButtonElement>(selector)!
const pick = () => get(".folder-import-preview .actions button").click()
const confirm = () => get(".folder-import-preview .primary")
const summary = () => get(".folder-import-preview").textContent
async function open(data: typeof stored = empty) {
  api.loadSessionFolders.mockResolvedValue(data)
  list.reset(true)
  await list.refresh()
  get(".session-folder-manage").click()
  get(".folder-import")?.click()
}
beforeEach(() => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
  api.loadWorkspaceSelection.mockResolvedValue({ scope: "main", workspaceId: "" })
  api.sessions.mockResolvedValue([{ sessionId: "a", title: "A", updatedAt: 1 }])
  api.previewLegacySessionFolders.mockResolvedValue(preview)
  list = new SessionList(vi.fn(), vi.fn(), vi.fn())
  const notice = document.createElement("div")
  notice.id = "notice"
  document.body.replaceChildren(list.root, notice)
})
afterEach(() => {
  list.reset(false)
  document.body.replaceChildren()
  vi.resetAllMocks()
})

it.each([{ ...empty, canImport: false }, stored])(
  "hides import when unavailable or already organized",
  async data => {
    await open(data)
    expect(get(".folder-import")).toBeNull()
    expect(get(".folder-import-preview")).toBeNull()
  },
)

it.each([false, true])(
  "waits for edits, shows counts and confirms once with optional sorting %s",
  async sort => {
    let saved!: () => void
    const write = new Promise<void>(resolve => {
      saved = resolve
    })
    await open()
    api.saveSessionFolders.mockReturnValueOnce(write)
    list.folders!.setCreated(false)
    pick()
    await Promise.resolve()
    expect(api.previewLegacySessionFolders).not.toHaveBeenCalled()
    saved()
    await vi.waitFor(() => expect(confirm()).toBeTruthy())
    expect(api.previewLegacySessionFolders).toHaveBeenCalledExactlyOnceWith("main")
    expect(summary()).toContain("已核实 1 个会话，跳过 4")
    expect(summary()).toContain("已遮挡 1")
    expect(summary()).not.toContain(preview.previewId)
    const checkbox = document.querySelector<HTMLInputElement>(".folder-import-preview input")!
    expect(checkbox.checked).toBe(false)
    if (sort) checkbox.click()
    api.loadSessionFolders.mockResolvedValue({ ...stored, sort: sort ? "created" : "activity" })
    confirm().click()
    confirm().click()
    await list.folders!.flush()
    expect(api.applyLegacySessionFolders).toHaveBeenCalledExactlyOnceWith("main", preview.previewId, sort)
    expect(api.saveSessionFolders).toHaveBeenCalledTimes(1)
    expect(get(".folder-import-preview")).toBeNull()
    expect(get("#notice").textContent).toContain("已核对")
    expect(list.folders!.created).toBe(sort)
    expect(list.folders!.folders).toEqual(stored.folders)
  },
)

it("drops cancelled, failed and stale previews without leaking a path or saving", async () => {
  let show!: (value: typeof preview) => void
  const pending = new Promise<typeof preview>(resolve => {
    show = resolve
  })
  api.previewLegacySessionFolders
    .mockResolvedValueOnce(null)
    .mockRejectedValueOnce(new Error("drawer/invalid-file private/path"))
    .mockReturnValueOnce(pending)
  await open()
  pick()
  await vi.waitFor(() => expect(get(".folder-import-preview .actions button").disabled).toBe(false))
  expect(confirm()).toBeNull()
  pick()
  await vi.waitFor(() => expect(summary()).toContain("文件无效"))
  expect(summary()).not.toContain("private/path")
  pick()
  await vi.waitFor(() => expect(api.previewLegacySessionFolders).toHaveBeenCalledTimes(3))
  list.reset(false)
  show(preview)
  await Promise.resolve()
  expect(confirm()).toBeNull()
  expect(api.applyLegacySessionFolders).not.toHaveBeenCalled()
})

it("permits a sort-only change with explicit consent", async () => {
  api.previewLegacySessionFolders.mockResolvedValue({ ...preview, folders: 0, sessions: 0 })
  await open()
  pick()
  await vi.waitFor(() => expect(confirm().disabled).toBe(true))
  get(".folder-import-preview input").click()
  expect(confirm().disabled).toBe(false)
  api.loadSessionFolders.mockResolvedValue({ ...empty, sort: "created" })
  confirm().click()
  await list.folders!.flush()
  expect(get("#notice").textContent).toContain("已核对")
})

it("reads back an uncertain write and rejects a second confirmation", async () => {
  await open()
  pick()
  await vi.waitFor(() => expect(confirm()).toBeTruthy())
  api.applyLegacySessionFolders.mockRejectedValueOnce(new Error("remote details"))
  api.loadSessionFolders.mockResolvedValue(stored)
  confirm().click()
  await list.folders!.flush()
  expect(summary()).not.toContain("remote details")
  expect(confirm()).toBeNull()
  expect(get("#notice").textContent).toBe("")
  expect(list.folders!.folders).toEqual(stored.folders)
  expect(api.saveSessionFolders).not.toHaveBeenCalled()
})

it.each(["disconnect", "read", "count"])("blocks editing until a verified refresh after %s", async reason => {
  await open()
  pick()
  await vi.waitFor(() => expect(confirm()).toBeTruthy())
  if (reason === "disconnect") api.loadSessionFolders.mockResolvedValueOnce({ ...stored, scope: "other" })
  else if (reason === "count") api.loadSessionFolders.mockResolvedValueOnce(empty)
  else api.loadSessionFolders.mockRejectedValueOnce(new Error("vault"))
  confirm().click()
  await list.folders!.flush()
  expect(get(".session-folder-manage").hidden).toBe(true)
  expect(summary()).toContain("请刷新")
  get(".folder-import-preview header button").click()
  api.loadSessionFolders.mockResolvedValue(stored)
  get('[aria-label="刷新会话"]').click()
  await list.folders!.flush()
  expect(list.folders!.folders).toEqual(stored.folders)
  expect(api.applyLegacySessionFolders).toHaveBeenCalledTimes(1)
  expect(api.saveSessionFolders).not.toHaveBeenCalled()
})
