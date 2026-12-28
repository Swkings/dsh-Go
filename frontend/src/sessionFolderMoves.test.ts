// @vitest-environment jsdom
import { afterEach, beforeAll, beforeEach, expect, it, vi } from "vitest"
import { applyLanguage, languages, tr } from "./i18n"
import { ReplyIndex } from "./replyIndex"
import { SessionList } from "./sessions"

const api = vi.hoisted(() => ({
  loadSessionFolders: vi.fn(),
  saveSessionFolders: vi.fn(),
  sessions: vi.fn(),
  loadWorkspaceSelection: vi.fn(),
  canDelete: vi.fn(),
}))
vi.mock("./api", () => ({ api, subscribe: () => () => {} }))

const folder = (id: string, ...sessionIds: string[]) => ({
  id,
  name: id,
  tint: null,
  emoji: "",
  collapsed: id === "Closed",
  sessionIds,
})
const original = [
  folder("Left", "older", "branch"),
  folder("Right", "root", "archived"),
  folder("Closed", "hidden"),
  folder("Empty"),
]
const row = (sessionId: string, updatedAt: number) => ({
  sessionId,
  title: sessionId,
  updatedAt,
  running: sessionId === "branch",
})
const versions = new ReplyIndex({
  forks: [{ parentSessionId: "root", childSessionId: "branch", parentPromptSeq: 3, childPromptSeq: 3 }],
  recent: ["branch"],
})
const q = <T extends HTMLElement = HTMLButtonElement>(selector: string) => document.querySelector<T>(selector)!
const click = (selector: string) => q(selector).click()
const bulk = () => {
  click(".session-folder-manage")
  click(".folder-bulk")
}
const checks = () => [...document.querySelectorAll<HTMLInputElement>(".folder-checks input")]
const names = () => [...document.querySelectorAll(".folder-checks span")].map(row => row.textContent)
const choose = () => click(".folder-selection .primary")
const all = () => click(".folder-select-all")
const undo = () => q(".folder-moved button")
const members = () => list.folders!.folders.map(f => f.sessionIds)
let list: SessionList

beforeAll(() => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
})
beforeEach(async () => {
  vi.useFakeTimers()
  api.loadSessionFolders.mockResolvedValue({ scope: "host", folders: original })
  api.loadWorkspaceSelection.mockResolvedValue({ scope: "host", workspaceId: "" })
  api.sessions.mockResolvedValue([
    row("root", 6),
    row("branch", 5),
    row("free", 4),
    row("older", 3),
    row("hidden", 2),
    row("archived", 1),
  ])
  list = new SessionList(vi.fn(), vi.fn(), vi.fn())
  document.body.replaceChildren(list.root)
  list.reset(true)
  list.setReplyIndex(versions)
  list.organize(["root"], ["archived"])
  await list.refresh()
})
afterEach(() => {
  list.reset(false)
  vi.useRealTimers()
  vi.resetAllMocks()
})

it("selects only visible representatives and restores each physical assignment, including split version groups", async () => {
  bulk()
  expect(names()).toEqual(["older", "branch", "free"])
  expect(q(".folder-checks label:nth-child(2) small").textContent).toBe("Right")
  expect(q(".folder-selection .primary").disabled).toBe(true)
  all()
  expect(checks().every(c => c.checked)).toBe(true)
  expect(q(".folder-select-all").textContent).toBe("取消全选")
  all()
  expect(checks().some(c => c.checked)).toBe(false)
  checks()[1].click()
  checks()[2].click()
  choose()
  expect(q(".folder-target").textContent).toBe("已选 2 个对话")
  expect(q(".folder-name:disabled")).toBeNull()
  expect(q(".folder-remove")).not.toBeNull()
  q<HTMLDialogElement>(".session-folder-editor").close()
  expect(checks().map(c => c.checked)).toEqual([false, true, true])
  choose()
  click(".folder-row:last-child .folder-name")
  expect(q(".folder-selection")).toBeNull()
  expect(members()).toEqual([["older"], ["archived"], ["hidden"], ["branch", "root", "free"]])
  await list.folders!.flush()
  expect(api.saveSessionFolders).toHaveBeenCalledExactlyOnceWith({
    scope: "host",
    sort: "activity",
    folders: list.folders!.folders,
  })
  expect(q(".folder-moved").textContent).toContain("已移到「Empty」")
  undo().click()
  await list.folders!.flush()
  expect(list.folders!.folders).toEqual(original)
  expect(api.saveSessionFolders).toHaveBeenLastCalledWith({ scope: "host", sort: "activity", folders: original })
  expect(api.canDelete).not.toHaveBeenCalled()
})

it("unfiles across folders and keeps a newly created folder empty after undo", () => {
  list.workspace.members = new Set(["root", "branch", "free", "hidden"])
  list.organize([], [])
  bulk()
  expect(names()).toEqual(["branch", "free"])
  all()
  choose()
  click(".folder-remove")
  expect(members()).toEqual([["older"], ["archived"], ["hidden"], []])
  expect(q(".folder-moved").textContent).toContain("已移出文件夹")
  bulk()
  all()
  choose()
  expect(q(".folder-remove")).toBeNull()
  click(".folder-new")
  const input = q<HTMLInputElement>(".session-folder-editor form input[type=text]")
  input.value = "Travel"
  input.dispatchEvent(new Event("input"))
  click(".session-folder-editor form .primary")
  expect(members()[0]).toEqual(["branch", "free"])
  undo().click()
  expect(list.folders!.folders[0].name).toBe("Travel")
  expect(members()).toEqual([[], ["older"], ["archived"], ["hidden"], []])
})

it("uses the live status filter and retires a pending destination when a selected row leaves the list", () => {
  click(".session-running-filter")
  bulk()
  expect(names()).toEqual(["branch"])
  all()
  choose()
  expect(q(".folder-name:disabled").textContent).toBe("Right")
  const remove = q(".folder-remove")
  list.organize([], ["archived", "branch"])
  expect(names()).toEqual([])
  expect(q(".folder-select-all").disabled).toBe(true)
  expect(q(".folder-selection .primary").disabled).toBe(true)
  remove.click()
  expect(api.saveSessionFolders).not.toHaveBeenCalled()
  expect(list.folders!.folders).toEqual(original)
})

it("prevents expired undo and requests from another connection from touching local folders", async () => {
  bulk()
  all()
  choose()
  click(".folder-remove")
  const beforeEdit = undo()
  list.folders!.toggle("Left")
  expect(undo()).toBeNull()
  beforeEdit.click()
  expect(list.folders!.folders[0].collapsed).toBe(true)
  expect(members()[0]).toEqual([])
  bulk()
  all()
  choose()
  click(".folder-row:last-child .folder-name")
  const beforeReset = undo()
  bulk()
  all()
  choose()
  const oldPick = q(".folder-remove")
  await list.folders!.flush()
  api.saveSessionFolders.mockClear()
  list.reset(true)
  await list.refresh()
  oldPick.click()
  beforeReset.click()
  await list.folders!.flush()
  expect(q("dialog")).toBeNull()
  expect(api.saveSessionFolders).not.toHaveBeenCalled()
  expect(list.folders!.folders).toEqual(original)
})

it("selects one physical representative per matching group and excludes archived search hits", async () => {
  api.sessions.mockResolvedValue(
    ["root", "branch", "archived"].map(id => ({ ...row(id, 2), title: "Matched " + id })),
  )
  await list.refresh()
  const search = q<HTMLInputElement>(".session-search input")
  search.value = "matched"
  search.dispatchEvent(new Event("input"))
  expect(document.querySelectorAll(".session-row")).toHaveLength(3)
  bulk()
  expect(names()).toEqual(["Matched branch"])
  all()
  choose()
  click(".folder-row:last-child .folder-name")
  expect(members()).toEqual([["older"], ["archived"], ["hidden"], ["branch", "root"]])
})

it("resolves assignments with the reply index that loaded while choosing a destination", () => {
  list.setReplyIndex(new ReplyIndex())
  click(".session-running-filter")
  bulk()
  all()
  choose()
  list.setReplyIndex(versions)
  click(".folder-remove")
  expect(members()).toEqual([["older"], ["archived"], ["hidden"], []])
  undo().click()
  expect(list.folders!.folders).toEqual(original)
})

it("offers the same short-lived undo for a single move", () => {
  click('.session-row button[aria-label="管理对话 · branch"]')
  click(".session-folder-move")
  click(".folder-remove")
  const expired = undo()
  vi.advanceTimersByTime(6000)
  expect(undo()).toBeNull()
  expired.click()
  expect(members()).toEqual([["older"], ["archived"], ["hidden"], []])
})

it("localizes selection and undo, including dialogs reached through the manage button", async () => {
  try {
    for (const code of Object.keys(languages)) {
      await applyLanguage(code)
      bulk()
      expect(q(".folder-selection h2").textContent).toBe(tr("批量移动对话"))
      all()
      expect(q(".folder-select-all").textContent).toBe(tr("取消全选"))
      choose()
      click(".folder-remove")
      expect(undo().textContent).toBe(tr("撤销"))
      undo().click()
    }
  } finally {
    await applyLanguage("zh")
  }
})
