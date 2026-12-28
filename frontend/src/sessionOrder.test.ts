// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { SessionList } from "./sessions"
import { ReplyIndex } from "./replyIndex"

const api = vi.hoisted(() => ({
  loadSessionFolders: vi.fn(),
  saveSessionFolders: vi.fn(),
  loadWorkspaceSelection: vi.fn(),
  sessions: vi.fn(),
  promptConnection: vi.fn(),
  sessionCreatedAt: vi.fn(),
}))
vi.mock("./api", () => ({ api, subscribe: () => () => {} }))

const row = (sessionId: string, updatedAt: number) => ({ sessionId, title: sessionId, updatedAt })
const sessions = [row("C", 40), row("B", 30), row("A", 20), row("D", 10)]
const titles = () => [...list.root.querySelectorAll(".session-summary")].map(node => node.textContent)
const choose = (value: string) =>
  document.querySelector<HTMLInputElement>(".session-sort input[value=" + value + "]")!.click()
const saved = { scope: "primary", sort: "created", folders: [] }
let list: SessionList

beforeEach(() => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
  api.loadSessionFolders.mockResolvedValue(saved)
  api.loadWorkspaceSelection.mockResolvedValue({ scope: "primary", workspaceId: "" })
  api.sessions.mockResolvedValue(sessions)
  api.promptConnection.mockResolvedValue("first")
  list = new SessionList(vi.fn(), vi.fn(), vi.fn())
  document.body.replaceChildren(list.root)
})
afterEach(() => {
  list.reset(false)
  document.body.replaceChildren()
  vi.resetAllMocks()
})

it("applies creation order immediately, keeps ties stable and uses activity for missing times", async () => {
  api.loadSessionFolders.mockResolvedValue({ ...saved, sort: "activity" })
  api.sessionCreatedAt.mockResolvedValue({ A: 12, B: 12, C: 8 })
  list.reset(true)
  list.setVisible(true)
  await list.refresh()
  expect(api.promptConnection).not.toHaveBeenCalled()
  list.root.querySelector<HTMLButtonElement>(".session-folder-manage")!.click()
  choose("created")
  await vi.waitFor(() => expect(titles()).toEqual(["A", "B", "D", "C"]))
  expect(api.sessionCreatedAt).toHaveBeenCalledExactlyOnceWith("first", ["C", "B", "A", "D"])
  expect(api.saveSessionFolders).toHaveBeenCalledExactlyOnceWith(saved)
  list.organize(["D"], [])
  expect(titles()).toEqual(["D", "A", "B", "C"])
  await list.refresh()
  expect(api.sessionCreatedAt).toHaveBeenCalledTimes(1)
  choose("activity")
  expect(titles()).toEqual(["D", "C", "B", "A"])
  await list.folders!.flush()
  expect(api.saveSessionFolders).toHaveBeenLastCalledWith({ ...saved, sort: "activity" })
})

it("reads only visible workspace representatives and groups them by the first event's local day", async () => {
  const today = Date.now()
  const old = today - 12 * 86400000
  api.sessions.mockResolvedValue(sessions.map(s => row(s.sessionId, today)))
  api.sessionCreatedAt.mockResolvedValue({ B: old, C: today })
  api.loadSessionFolders.mockResolvedValue({
    ...saved,
    folders: [{ id: "hide", name: "Hidden", collapsed: true, sessionIds: ["C"] }],
  })
  list.reset(true)
  list.setReplyIndex(
    new ReplyIndex({
      forks: [{ parentSessionId: "A", parentPromptSeq: 1, childSessionId: "B", childPromptSeq: 1 }],
      recent: ["B"],
    }),
  )
  await list.refresh()
  list.workspace.members = new Set(["A", "B", "C"])
  expect(api.promptConnection).not.toHaveBeenCalled()
  list.setVisible(true)
  await vi.waitFor(() => expect(list.root.querySelector("h3")?.textContent).toBe("更早"))
  expect(api.sessionCreatedAt).toHaveBeenCalledExactlyOnceWith("first", ["B"])
  list.folders!.toggle("hide")
  await vi.waitFor(() => expect(api.sessionCreatedAt).toHaveBeenLastCalledWith("first", ["C"]))
})

it("drops upcoming batches when hidden and never applies an earlier connection's results", async () => {
  api.sessions.mockResolvedValue(Array.from({ length: 47 }, (_, i) => row(String(i), 100 - i)))
  let done!: (result: object) => void
  api.sessionCreatedAt.mockReturnValueOnce(
    new Promise(resolve => {
      done = resolve
    }),
  )
  list.reset(true)
  list.setVisible(true)
  await list.refresh()
  await vi.waitFor(() => expect(api.sessionCreatedAt).toHaveBeenCalledOnce())
  expect(api.sessionCreatedAt.mock.lastCall![1].length).toBeLessThan(47)
  list.setVisible(false)
  list.reset(true)
  api.sessions.mockResolvedValue([row("0", 10), row("1", 9)])
  await list.refresh()
  done({ "1": 500 })
  await Promise.resolve()
  expect(api.sessionCreatedAt).toHaveBeenCalledOnce()
  api.promptConnection.mockResolvedValue("new")
  api.sessionCreatedAt.mockResolvedValue({})
  list.setVisible(true)
  await vi.waitFor(() => expect(api.sessionCreatedAt).toHaveBeenLastCalledWith("new", ["0", "1"]))
  expect(titles()).toEqual(["0", "1"])
})

it("does not read stale inventory after an error, then resumes on a successful refresh", async () => {
  list.reset(true)
  await list.refresh()
  api.sessions.mockRejectedValueOnce(new Error("read failed"))
  await list.refresh()
  list.setVisible(true)
  expect(api.promptConnection).not.toHaveBeenCalled()
  await list.refresh()
  await vi.waitFor(() => expect(api.sessionCreatedAt).toHaveBeenCalledOnce())
})
