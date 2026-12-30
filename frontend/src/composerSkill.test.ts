// @vitest-environment jsdom
import { beforeEach, expect, it, vi } from "vitest"
import { Chat } from "./chat"
import { Composer, Draft } from "./composer"
import { insertSkillToken } from "./composerSkill"
import { WorkspacePicker } from "./workspacePicker"

const api = vi.hoisted(() => ({
  onChat: vi.fn(),
  watch: vi.fn(),
  unwatch: vi.fn(),
  commands: vi.fn(),
  inbox: vi.fn(async () => ({ items: [] })),
  loadDrafts: vi.fn(),
  saveDrafts: vi.fn(),
  saveLastSession: vi.fn(),
  loadWorkspaceSelection: vi.fn(),
  saveWorkspaceSelection: vi.fn(),
  promptConnection: vi.fn(),
  createNewChat: vi.fn(),
  applyChatOption: vi.fn(),
  send: vi.fn(),
  sendWithFiles: vi.fn(),
  executeCommand: vi.fn(),
}))
vi.mock("./api", () => ({ api, subscribe: () => vi.fn() }))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({}))

beforeEach(() => {
  vi.resetAllMocks()
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
    },
  )
  document.body.innerHTML = '<div id="notice"></div>'
  api.promptConnection.mockResolvedValue("owner")
  api.createNewChat.mockResolvedValue({ sessionId: "new" })
  api.commands.mockResolvedValue([])
})

it.each([
  ["", 0, 0, "/go ", 4],
  ["先看后面", 1, 2, "先看 /go 后面", 7],
  ["A\nB", 1, 1, "A /go\nB", 6],
  ["/goals x/go /go\nmore", 0, 0, "/goals x/go /go\nmore", 16],
  ["a /go", 0, 1, "a /go", 5],
  ["/goal", 5, 5, "/goal /go ", 10],
  [" /go.", 0, 0, "/go /go.", 4],
])("在选区末尾插入完整词，已有同名技能只移动光标 %j", (text, start, end, expected, caret) => {
  const input = document.createElement("textarea")
  input.value = text
  input.setSelectionRange(start, end)
  const edits = vi.fn()
  input.oninput = edits
  insertSkillToken(input, "go")
  expect(input.value).toBe(expected)
  expect(input.selectionStart).toBe(caret)
  expect(input.selectionEnd).toBe(caret)
  expect(edits).toHaveBeenCalledTimes(expected === text ? 0 : 1)
})

it("新对话先回读已存草稿，切到所属项目且保留预设和权限，用户确认才投递", async () => {
  const setup = { preset: "minimal", permission: "workspace-write" }
  api.loadWorkspaceSelection.mockResolvedValue({ scope: "host", workspaceId: "" })
  api.loadDrafts.mockResolvedValue({ scope: "host", texts: [{ id: "", text: "检查尾部", setup }] })
  const chat = new Chat(vi.fn(), vi.fn(), vi.fn())
  chat.bindConnection(Promise.resolve("owner"))
  document.body.append(chat.root)
  const picker = new WorkspacePicker((...args) => chat.setWorkspace(...args), vi.fn())
  picker.reset(true)
  picker.setWorkspaces(
    new Map([["p", { workspaceId: "p", title: "项目", path: "/project", sessionIds: ["source"] }]]),
  )
  expect(picker.select("p")).toBe(true)
  expect(picker.select("gone")).toBe(false)
  chat.bindDrafts(true)
  await chat.useSkill("go")
  await picker.flush()
  const input = chat.root.querySelector("textarea")!
  expect(input.value).toBe("检查尾部 /go ")
  expect(document.activeElement).toBe(input)
  expect(picker.root.value).toBe("p")
  expect(api.saveWorkspaceSelection).toHaveBeenCalledExactlyOnceWith({ scope: "host", workspaceId: "p" })
  expect(api.createNewChat).not.toHaveBeenCalled()
  expect(api.sendWithFiles).not.toHaveBeenCalled()
  await chat.flushDrafts()
  expect(api.saveDrafts).toHaveBeenCalledWith("host", [{ id: "", text: input.value, setup }])
  input.form!.requestSubmit()
  await vi.waitFor(() =>
    expect(api.sendWithFiles).toHaveBeenCalledExactlyOnceWith(
      "owner",
      "new",
      "检查尾部 /go ",
      expect.any(String),
      [],
      [],
    ),
  )
  expect(api.createNewChat).toHaveBeenCalledExactlyOnceWith("owner", "", "p", "minimal")
  expect(api.applyChatOption).toHaveBeenCalledExactlyOnceWith("owner", "new", { permission: setup.permission })
})

it("技能与本地命令同名，切换会话再返回只交付文字，不调用命令", async () => {
  const chat = new Chat(vi.fn(), vi.fn(), vi.fn())
  chat.bindConnection(Promise.resolve("owner"))
  document.body.append(chat.root)
  chat.open("one")
  await chat.useSkill("new")
  chat.open("two")
  const input = chat.root.querySelector("textarea")!
  expect(input.value).toBe("")
  chat.open("one")
  expect(input.value).toBe("/new ")
  expect(api.send).not.toHaveBeenCalled()
  input.form!.requestSubmit()
  await vi.waitFor(() => expect(api.send).toHaveBeenCalledExactlyOnceWith("one", "/new ", expect.any(String), []))
  expect(api.executeCommand).not.toHaveBeenCalled()
  expect(api.commands).not.toHaveBeenCalled()
})

it("带附件、引用、问题的草稿保留上下文，删除手选技能后才可恢复直答", () => {
  const view = new Composer(vi.fn(), vi.fn(), { session: true })
  document.body.append(view.root)
  const draft = new Draft()
  draft.text = "检查附件"
  draft.quote = "引用"
  const img = { name: "test.png", data: "", mediaType: "image/png" }
  draft.images.push(img)
  view.fill(draft, false)
  const input = view.root.querySelector("textarea")!
  input.setSelectionRange(0, 2)
  expect(view.insertSkill("check")).toBe(true)
  expect(draft.text).toBe("检查 /check 附件")
  expect(draft.quote).toBe("引用")
  expect(draft.images).toEqual([img])
  draft.quote = ""
  draft.images = []
  view.running(true)
  view.setQuestions({ answer: { disabled: false, submit: vi.fn() } })
  expect(view.answer).toBeUndefined()
  input.value = "改为回答"
  input.dispatchEvent(new Event("input"))
  expect(view.answer).toBeDefined()
  draft.sending = true
  expect(view.insertSkill("go")).toBe(false)
  expect(draft.text).toBe("改为回答")
})

it.each(["session", "workspace", "host", "leave"])("迟到的草稿不写到其他目标 %s", async reason => {
  let ready!: () => void
  api.loadDrafts.mockImplementation(
    () =>
      new Promise(resolve => {
        ready = () => resolve({ scope: "saved", texts: [] })
      }),
  )
  const chat = new Chat(vi.fn(), vi.fn(), vi.fn())
  chat.bindConnection(Promise.resolve("owner"))
  document.body.append(chat.root)
  chat.bindDrafts(true)
  const insert = chat.useSkill("go")
  if (reason === "session") chat.open("other")
  if (reason === "workspace") chat.setWorkspace("new", "other")
  if (reason === "host") chat.bindDrafts(false)
  if (reason === "leave") chat.root.hidden = true
  ready()
  await insert
  expect(chat.root.querySelector("textarea")!.value).toBe("")
  expect(api.saveDrafts).not.toHaveBeenCalled()
})
