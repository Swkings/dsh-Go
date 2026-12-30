// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { Chat } from "./chat"
import { SessionList } from "./sessions"

const api = vi.hoisted(() => ({
  loadDrafts: vi.fn(),
  loadSessionFolders: vi.fn(),
  loadSessionSeen: async () => ({ scope: "desk", baseline: 3, seen: {} }),
  loadWorkspaceSelection: async () => ({ scope: "desk", workspaceId: "" }),
  saveWorkspaceSelection: vi.fn(),
  saveLastSession: vi.fn(),
  saveSessionFolders: vi.fn(),
  saveDrafts: vi.fn(),
  saveSessionSeen: vi.fn(),
  sessions: vi.fn(),
  promptConnection: vi.fn(),
  createNewChat: vi.fn(),
  onChat: vi.fn(),
  watch: vi.fn(),
  unwatch: vi.fn(),
  sendWithFiles: vi.fn(),
  send: vi.fn(),
}))
vi.mock("./api", () => ({ api, subscribe: () => vi.fn() }))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({}))

const folders = [
  { id: "work", name: "项目", tint: 2, emoji: "", sessionIds: ["existing"], collapsed: true },
  { id: "notes", name: "笔记", tint: null, emoji: "📚", sessionIds: [], collapsed: false },
]
const saved = { scope: "desk", sort: "activity", folders }
const inputText = "首条消息"
let list: SessionList
let chat: Chat
let input: HTMLTextAreaElement
let picker: HTMLSelectElement
const start = () => list.root.querySelector<HTMLButtonElement>(".session-folder-start")!.click()
const submit = () => input.form!.requestSubmit()
const pick = (id: string) => {
  picker.value = id
  picker.dispatchEvent(new Event("change"))
}

beforeEach(async () => {
  vi.resetAllMocks()
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
    },
  )
  localStorage.setItem("dsh-go.chat-suggestions", "false")
  document.body.innerHTML = '<div id="notice"></div>'
  api.sessions.mockResolvedValue([{ sessionId: "existing", title: "Other", updatedAt: 1 }])
  api.loadDrafts.mockResolvedValue({ scope: "desk", texts: [{ id: "", text: inputText }] })
  api.loadSessionFolders.mockResolvedValue(saved)
  api.promptConnection.mockResolvedValue("current")
  api.createNewChat.mockResolvedValue({ sessionId: "new" })
  list = new SessionList(
    id => {
      if (!id && !chat.sessionID) list.select("")
      chat.open(id)
    },
    id => chat.remove(id),
    vi.fn(),
    (id, title, pending) => chat.setWorkspace(id, title, pending),
  )
  chat = new Chat(id => list.select(id), () => void list.refresh(), vi.fn(), undefined, list.newChatFolder)
  chat.bindConnection(Promise.resolve("owner"))
  document.body.append(list.root, chat.root)
  list.reset(true)
  await chat.bindDrafts(true)
  await list.refresh()
  input = chat.root.querySelector("textarea")!
  picker = chat.root.querySelector(".new-chat-folder select")!
})

afterEach(() => {
  chat.reset()
  list.reset(false)
  vi.unstubAllGlobals()
  localStorage.clear()
})

it("折叠的文件夹也可开新对话，沿用工作区和草稿，确认创建后只归入一次", async () => {
  chat.open("existing")
  const space = { workspaceId: "space", title: "Project", path: "/p", sessionIds: ["existing"] }
  list.workspace.setWorkspaces(new Map([["space", space]]))
  list.workspace.select("space")
  let created!: (result: { sessionId: string }) => void
  api.createNewChat.mockReturnValueOnce(new Promise<{ sessionId: string }>(resolve => (created = resolve)))
  start()
  expect(chat.sessionID).toBe("")
  expect(input.value).toBe(inputText)
  expect(picker.value).toBe("work")
  expect(api.createNewChat).not.toHaveBeenCalled()
  expect(api.saveSessionFolders).not.toHaveBeenCalled()
  submit()
  await vi.waitFor(() => expect(api.createNewChat).toHaveBeenCalledExactlyOnceWith("current", "", "space", ""))
  expect(api.saveSessionFolders).not.toHaveBeenCalled()
  expect(api.sendWithFiles).not.toHaveBeenCalled()
  created({ sessionId: "new" })
  await vi.waitFor(() => expect(api.sendWithFiles).toHaveBeenCalledOnce())
  await list.folders!.flush()
  expect(chat.sessionID).toBe("new")
  expect(api.saveSessionFolders).toHaveBeenCalledExactlyOnceWith({
    ...saved,
    folders: [{ ...folders[0], sessionIds: ["new", "existing"] }, folders[1]],
  })
  expect(picker.value).toBe("")
  expect(list.workspace.root.value).toBe("space")
  expect(api.sendWithFiles).toHaveBeenCalledWith("current", "new", inputText, expect.any(String), [], [])
})

it("可以改选和清除文件夹，不污染工作目录，创建失败重试仍归入所选文件夹", async () => {
  start()
  pick("")
  expect(picker.value).toBe("")
  pick("notes")
  api.createNewChat.mockRejectedValueOnce(new Error("dsh/chat-create-failed"))
  submit()
  await vi.waitFor(() => expect(input.readOnly).toBe(false))
  expect(input.value).toBe(inputText)
  expect(picker.value).toBe("notes")
  expect(api.saveSessionFolders).not.toHaveBeenCalled()
  expect(api.send).not.toHaveBeenCalled()
  submit()
  await vi.waitFor(() => expect(api.sendWithFiles).toHaveBeenCalledOnce())
  await list.folders!.flush()
  expect(api.createNewChat).toHaveBeenLastCalledWith("current", "", "", "")
  expect(api.saveSessionFolders).toHaveBeenCalledExactlyOnceWith({
    ...saved,
    folders: [folders[0], { ...folders[1], sessionIds: ["new"] }],
  })
})

it.each(["改选", "删除", "另外的对话", "同名文件夹的新主机"])("等待创建时%s，迟到结果不归入文件夹也不发送", async kind => {
  let created!: (result: { sessionId: string }) => void
  api.createNewChat.mockReturnValueOnce(new Promise<{ sessionId: string }>(resolve => (created = resolve)))
  start()
  submit()
  await vi.waitFor(() => expect(api.createNewChat).toHaveBeenCalledOnce())
  if (kind === "改选") pick("notes")
  if (kind === "删除") list.folders!.change({ kind: "delete", id: "work" })
  if (kind === "另外的对话") chat.open("existing")
  if (kind === "同名文件夹的新主机") {
    chat.reset()
    api.loadSessionFolders.mockResolvedValue({ ...saved, scope: "other" })
    list.reset(true)
    await list.refresh()
    start()
  }
  await list.folders!.flush()
  api.saveSessionFolders.mockClear()
  created({ sessionId: "late" })
  await new Promise(resolve => setTimeout(resolve, 0))
  expect(api.saveSessionFolders).not.toHaveBeenCalled()
  expect(api.send).not.toHaveBeenCalled()
  expect(api.sendWithFiles).not.toHaveBeenCalled()
  expect(chat.sessionID).toBe(kind === "另外的对话" ? "existing" : "")
  if (kind === "另外的对话") chat.open("")
  if (kind !== "同名文件夹的新主机") expect(input.value).toBe(inputText)
})

it("重命名更新选择器，彻底删除后隐藏，普通新建不继承上一次的文件夹", async () => {
  start()
  list.folders!.change({ kind: "edit", id: "work", name: "项目 A", tint: 1, emoji: "" })
  expect(picker.selectedOptions[0]?.text).toBe("项目 A")
  list.select("")
  expect(picker.value).toBe("")
  list.folders!.change({ kind: "delete", id: "work" })
  list.folders!.change({ kind: "delete", id: "notes" })
  expect(list.newChatFolder.root.hidden).toBe(true)
  expect(list.root.querySelector(".session-folder-start")).toBeNull()
})

it("等待连接核对时改选文件夹，保留输入且不创建空会话", async () => {
  let done!: (key: string) => void
  api.promptConnection.mockReturnValueOnce(new Promise<string>(resolve => (done = resolve)))
  start()
  chat.setWorkspace("project", "Work")
  submit()
  await vi.waitFor(() => expect(api.promptConnection).toHaveBeenCalledOnce())
  pick("notes")
  done("current")
  await vi.waitFor(() => expect(input.readOnly).toBe(false))
  expect(input.value).toBe(inputText)
  expect(picker.value).toBe("notes")
  expect(api.createNewChat).not.toHaveBeenCalled()
  expect(api.saveSessionFolders).not.toHaveBeenCalled()
})

it("发送失败后重发沿用已创建并归入文件夹的会话", async () => {
  api.sendWithFiles.mockRejectedValueOnce(new Error("send failed"))
  start()
  submit()
  await vi.waitFor(() => expect(input.readOnly).toBe(false))
  expect(chat.sessionID).toBe("new")
  expect(input.value).toBe(inputText)
  expect(picker.value).toBe("")
  expect(api.saveSessionFolders).toHaveBeenCalledOnce()
  submit()
  await vi.waitFor(() => expect(api.send).toHaveBeenCalledOnce())
  expect(api.createNewChat).toHaveBeenCalledOnce()
  expect(api.saveSessionFolders).toHaveBeenCalledOnce()
  expect(api.sendWithFiles.mock.calls[0][1]).toBe("new")
  expect(api.send.mock.calls[0][0]).toBe("new")
})
