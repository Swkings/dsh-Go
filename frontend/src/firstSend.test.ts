// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import type { ChatEvent, ChatSetup } from "./api"
import { Chat } from "./chat"

const api = vi.hoisted(() => ({
  onChat: vi.fn(),
  watch: vi.fn(),
  inbox: vi.fn(async () => ({ items: [] })),
  loadDrafts: vi.fn(),
  saveDrafts: vi.fn(),
  saveLastSession: vi.fn(),
  promptConnection: vi.fn(),
  createNewChat: vi.fn(),
  applyChatOption: vi.fn(),
  executeCommand: vi.fn(),
  send: vi.fn(),
  sendWithFiles: vi.fn(),
}))
vi.mock("./api", () => ({ api, subscribe: () => vi.fn(), rpc: async () => null }))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({}))

const text = "请检查变更"
const model = { provider: "test", model: "basic", reasoningEffort: "low" }
const permission = { permission: "workspace-write" }
const setup = { preset: "minimal", ...permission, ...model }
const initial = { id: "", text, setup }
const refresh = vi.fn()
let chat: Chat
let input: HTMLTextAreaElement
let emit: (event: ChatEvent) => void

afterEach(() => localStorage.removeItem("dsh-go.chat-suggestions"))

beforeEach(() => {
  // Keep first-send connection checks independent from the welcome screen subscription.
  localStorage.setItem("dsh-go.chat-suggestions", "false")
  vi.resetAllMocks()
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
    },
  )
  api.onChat.mockImplementation(fn => (emit = fn))
  api.promptConnection.mockResolvedValue("generation")
  api.createNewChat.mockResolvedValue({ sessionId: "new" })
  api.executeCommand.mockResolvedValue({ kind: "success", commandId: "plan-1" })
})

async function start(draft: { id: string; text: string; setup?: ChatSetup } = initial, space = "", submit = true) {
  api.loadDrafts.mockResolvedValue({ scope: "owner", texts: [draft] })
  document.body.innerHTML = '<div id="notice"></div>'
  chat = new Chat(vi.fn(), refresh, vi.fn())
  chat.bindConnection(Promise.resolve("owner"))
  document.body.append(chat.root)
  chat.bindDrafts(true)
  if (draft.id) chat.open(draft.id)
  await chat.resumeDrafts()
  input = chat.root.querySelector("textarea")!
  expect(input.value).toBe(draft.text)
  noDelivery()
  if (space) chat.setWorkspace(space, "Selected project")
  if (submit) input.form!.requestSubmit()
}

const recentSpaces = new Map([
  ["project", { workspaceId: "project", path: "/work", title: "Project", sessionIds: ["a"] }],
])

it("远程首发等待工作区与会话，提示最近使用项并沿用原连接", async () => {
  await start({ id: "", text }, "", false)
  const remote = chat.remoteWorkspace(true)!
  remote.sessions([])
  input.form!.requestSubmit()
  await vi.waitFor(() => expect(api.promptConnection).toHaveBeenCalledOnce())
  expect(api.createNewChat).not.toHaveBeenCalled()
  remote.registry(recentSpaces)
  expect(chat.root.querySelector<HTMLInputElement>(".directory input")!.placeholder).toContain("Project")
  await vi.waitFor(() => expect(api.sendWithFiles).toHaveBeenCalledOnce())
  expect(api.createNewChat).toHaveBeenCalledExactlyOnceWith("generation", "", "project", "")
  expect(api.sendWithFiles).toHaveBeenCalledWith("generation", "new", text, expect.any(String), [], [])
})

it.each(["host", "workspace"])("等待远程列表期间切换 %s 不再创建或发送", async change => {
  await start({ id: "", text }, "", false)
  const remote = chat.remoteWorkspace(true)!
  remote.sessions([])
  input.form!.requestSubmit()
  await vi.waitFor(() => expect(api.promptConnection).toHaveBeenCalledOnce())
  if (change === "host") chat.remoteWorkspace(true)
  else chat.setWorkspace("other", "Other")
  remote.registry(recentSpaces)
  await vi.waitFor(() => expect(input.readOnly).toBe(false))
  expect(api.createNewChat).not.toHaveBeenCalled()
  expect(input.value).toBe(text)
  noDelivery()
})

it("手填目录优先于最近使用的工作区", async () => {
  await start({ id: "", text }, "", false)
  const remote = chat.remoteWorkspace(true)!
  remote.sessions([])
  remote.registry(recentSpaces)
  const directory = chat.root.querySelector<HTMLInputElement>(".directory input")!
  directory.value = "/notes"
  directory.dispatchEvent(new Event("input"))
  input.form!.requestSubmit()
  await vi.waitFor(() => expect(api.createNewChat).toHaveBeenCalledExactlyOnceWith("generation", "/notes", "", ""))
})

it("手动工作区不等待最近使用项", async () => {
  await start({ id: "", text }, "manual", false)
  chat.remoteWorkspace(true)
  input.form!.requestSubmit()
  await vi.waitFor(() =>
    expect(api.createNewChat).toHaveBeenCalledExactlyOnceWith("generation", "", "manual", ""),
  )
})

function noDelivery() {
  expect(api.send).not.toHaveBeenCalled()
  expect(api.sendWithFiles).not.toHaveBeenCalled()
  expect(api.executeCommand).not.toHaveBeenCalled()
}

it("权限成功后模型失败，重启仅恢复模型，确认前不投递，纯文本仍绑定本次连接", async () => {
  api.applyChatOption.mockResolvedValueOnce(undefined).mockRejectedValueOnce(new Error("dsh/chat-model-failed"))
  await start()
  await vi.waitFor(() => expect(input.readOnly).toBe(false))
  expect(input.value).toBe(text)
  expect(chat.sessionID).toBe("new")
  expect(chat.root.querySelector(".composer .problem")!.textContent).toContain("主机未确认模型")
  expect(api.saveDrafts).toHaveBeenNthCalledWith(1, "owner", [
    { id: "", text: "" },
    { id: "new", text, setup: { ...permission, ...model } },
  ])
  const [pending] = api.saveDrafts.mock.lastCall![1]
  expect(pending).toEqual({ id: "new", text, setup: model })
  noDelivery()

  chat.reset()
  api.promptConnection.mockResolvedValue("reopened")
  let confirm!: () => void
  api.applyChatOption.mockReturnValueOnce(new Promise<void>(resolve => (confirm = resolve)))
  await start(pending)
  await vi.waitFor(() => expect(api.applyChatOption).toHaveBeenCalledTimes(3))
  expect(api.createNewChat).toHaveBeenCalledExactlyOnceWith("generation", "", "", "minimal")
  expect(api.applyChatOption.mock.calls).toEqual([
    ["generation", "new", permission],
    ["generation", "new", model],
    ["reopened", "new", model],
  ])
  noDelivery()
  confirm()
  await vi.waitFor(() => expect(input.value).toBe(""))
  expect(api.sendWithFiles).toHaveBeenCalledExactlyOnceWith("reopened", "new", text, expect.any(String), [], [])
  expect(api.send).not.toHaveBeenCalled()
  await chat.flushDrafts()
  expect(api.saveDrafts).toHaveBeenLastCalledWith("owner", [{ id: "new", text: "" }])
})

it("主机未确认权限时，保留已创建会话的文字和待办设置，模型与消息都不送出", async () => {
  api.applyChatOption.mockRejectedValueOnce(new Error("dsh/chat-permission-failed"))
  await start()
  await vi.waitFor(() => expect(input.readOnly).toBe(false))
  expect(chat.root.querySelector(".composer .problem")!.textContent).toContain("主机未确认权限")
  expect(api.applyChatOption).toHaveBeenCalledExactlyOnceWith("generation", "new", permission)
  expect(input.value).toBe(text)
  expect(api.saveDrafts.mock.lastCall![1]).toContainEqual({ id: "new", text, setup: { ...permission, ...model } })
  noDelivery()
})

it("仅选预设时创建后仍通过原连接代次发送纯文本", async () => {
  await start({ id: "", text, setup: { preset: "minimal" } })
  await vi.waitFor(() => expect(input.value).toBe(""))
  expect(api.createNewChat).toHaveBeenCalledExactlyOnceWith("generation", "", "", "minimal")
  expect(api.applyChatOption).not.toHaveBeenCalled()
  expect(api.sendWithFiles).toHaveBeenCalledExactlyOnceWith("generation", "new", text, expect.any(String), [], [])
  expect(api.send).not.toHaveBeenCalled()
})

it.each([{ id: "", text }, initial, { id: "", text: "/plan off" }])(
  "新建返回前离开，保留两边的草稿与首发设置 %j",
  async draft => {
    let created!: (result: { sessionId: string }) => void
    api.createNewChat.mockReturnValueOnce(new Promise<{ sessionId: string }>(resolve => (created = resolve)))
    await start(draft)
    await vi.waitFor(() => expect(api.createNewChat).toHaveBeenCalledOnce())
    chat.open("other")
    input.value = "另一条草稿"
    input.dispatchEvent(new Event("input"))
    created({ sessionId: "new" })
    await new Promise(resolve => setTimeout(resolve, 0))
    await chat.flushDrafts()
    expect(chat.sessionID).toBe("other")
    expect(input.value).toBe("另一条草稿")
    expect(api.applyChatOption).not.toHaveBeenCalled()
    expect(api.saveDrafts).toHaveBeenCalledExactlyOnceWith("owner", [{ id: "other", text: "另一条草稿" }])
    chat.open("new")
    expect(input.value).toBe("")
    chat.open("")
    expect(input.value).toBe(draft.text)
    noDelivery()
  },
)

it.each([text, "/plan off"])("核对主机时切走再切回，原提交不创建会话 %s", async line => {
  let ready!: (connection: string) => void
  api.promptConnection.mockReturnValueOnce(new Promise<string>(resolve => (ready = resolve)))
  await start({ id: "", text: line })
  await vi.waitFor(() => expect(api.promptConnection).toHaveBeenCalledOnce())
  chat.open("other")
  chat.open("")
  ready("generation")
  await new Promise(resolve => setTimeout(resolve, 0))
  expect(api.createNewChat).not.toHaveBeenCalled()
  expect(input.value).toBe(line)
  expect(input.readOnly).toBe(false)
  noDelivery()
})

it.each(["远程工作区", "创建", "隐藏文档", "离开页面", "工作区切回", "页面已隐藏"])(
  "离开新对话后收到迟到结果，保留草稿并停止投递 · %s",
  async step => {
    let ready!: () => void
    const wait = new Promise<void>(resolve => (ready = resolve))
    api.createNewChat.mockReturnValueOnce(wait.then(() => ({ sessionId: "late" })))
    await start({ id: "", text }, "", false)
    const remote = step === "远程工作区" ? chat.remoteWorkspace(true) : undefined
    remote?.sessions([])
    const destination = remote && vi.spyOn(remote, "destination")
    input.form!.requestSubmit()
    await vi.waitFor(() => expect(destination ?? api.createNewChat).toHaveBeenCalledOnce())
    if (step === "隐藏文档") chat.hideDocument()
    else if (step === "页面已隐藏") chat.root.hidden = true
    else if (step === "离开页面") chat.leaveForeground()
    else if (step === "工作区切回") {
      chat.setWorkspace("other", "Other")
      chat.setWorkspace("", "")
    } else {
      chat.open("other")
      chat.open("")
    }
    chat.enterForeground()
    remote?.registry(recentSpaces)
    ready()
    await new Promise(resolve => setTimeout(resolve, 0))
    expect(api.createNewChat).toHaveBeenCalledTimes(remote ? 0 : 1)
    expect(chat.sessionID).toBe("")
    expect(input.readOnly).toBe(false)
    expect(input.value).toBe(text)
    await chat.flushDrafts()
    expect(api.saveDrafts).not.toHaveBeenCalled()
    noDelivery()
  },
)

it.each([true, false])("切回后再次首发，旧创建成功 %s 不得解除新提交的忙态或消费设置", async success => {
  let finish!: () => void
  let second!: () => void
  api.createNewChat.mockReturnValueOnce(
    new Promise((resolve, reject) => {
      finish = () => (success ? resolve({ sessionId: "late" }) : reject(new Error("old creation failed")))
    }),
  )
  api.createNewChat.mockReturnValueOnce(new Promise(resolve => (second = () => resolve({ sessionId: "next" }))))
  await start()
  await vi.waitFor(() => expect(api.createNewChat).toHaveBeenCalledOnce())
  chat.open("other")
  chat.open("")
  expect(input.readOnly).toBe(false)
  input.value = "新内容"
  input.dispatchEvent(new Event("input"))
  input.form!.requestSubmit()
  await vi.waitFor(() => expect(api.createNewChat).toHaveBeenCalledTimes(2))
  expect(api.createNewChat).toHaveBeenLastCalledWith("generation", "", "", "minimal")
  finish()
  await new Promise(resolve => setTimeout(resolve, 0))
  expect(chat.sessionID).toBe("")
  expect(input.readOnly).toBe(true)
  expect(input.value).toBe("新内容")
  expect(chat.root.querySelector(".composer .problem")!.textContent).toBe("")
  expect(api.applyChatOption).not.toHaveBeenCalled()
  noDelivery()
  second()
  await vi.waitFor(() => expect(input.value).toBe(""))
  expect(api.applyChatOption.mock.calls).toEqual([
    ["generation", "next", permission],
    ["generation", "next", model],
  ])
  expect(api.sendWithFiles).toHaveBeenCalledExactlyOnceWith(
    "generation",
    "next",
    "新内容",
    expect.any(String),
    [],
    [],
  )
})

it.each(["主机", "会话", "会话并切回"])("权限回执前切换%s，迟到结果不继续应用模型或发送", async target => {
  let confirm!: () => void
  api.applyChatOption.mockReturnValueOnce(new Promise<void>(resolve => (confirm = resolve)))
  await start()
  await vi.waitFor(() => expect(api.applyChatOption).toHaveBeenCalledOnce())
  if (target === "主机") chat.reset()
  chat.open(target === "主机" ? "new" : "other")
  input.value = "另一条草稿"
  input.dispatchEvent(new Event("input"))
  if (target === "会话并切回") chat.open("new")
  refresh.mockClear()
  confirm()
  await vi.waitFor(() => expect(refresh).toHaveBeenCalled())
  expect(api.applyChatOption).toHaveBeenCalledOnce()
  if (target === "会话并切回") {
    expect(input.value).toBe(text)
    expect(api.saveDrafts.mock.lastCall![1]).toContainEqual({ id: "new", text, setup: model })
    chat.open("other")
  }
  expect(input.value).toBe("另一条草稿")
  noDelivery()
  await chat.flushDrafts()
})

it.each([true, false])("首条主机指令等待所属快照，定制选项 %s", async configured => {
  const sessionId = "new"
  await start({ id: "", text: "/plan off", setup: configured ? setup : undefined })
  await vi.waitFor(() => expect(api.watch).toHaveBeenCalledWith(sessionId, -1, "owner"))
  noDelivery()
  expect(api.applyChatOption).toHaveBeenCalledTimes(configured ? 2 : 0)
  emit({ type: "snapshot", sessionId, scope: "current", messages: [] })
  await vi.waitFor(() => expect(input.value).toBe(""))
  expect(api.executeCommand).toHaveBeenCalledExactlyOnceWith(sessionId, "current", "/plan off")
  expect(api.send).not.toHaveBeenCalled()
  expect(api.sendWithFiles).not.toHaveBeenCalled()
})

it("首次订阅在权限回执前已失败，指令不再等待快照并保留原文", async () => {
  api.watch.mockRejectedValueOnce(new Error("dsh/disconnected"))
  let confirm!: () => void
  api.applyChatOption.mockReturnValueOnce(new Promise<void>(resolve => (confirm = resolve)))
  await start({ id: "", text: "/plan off", setup: permission })
  await vi.waitFor(() => expect(chat.root.querySelector(".chat-status button")).toBeTruthy())
  confirm()
  await vi.waitFor(() => expect(input.readOnly).toBe(false))
  noDelivery()
  expect(input.value).toBe("/plan off")
  expect(api.saveDrafts).toHaveBeenLastCalledWith("owner", [{ id: "new", text: "/plan off" }])
})

it("默认首条消息只核对一次主机，创建和投递使用同一连接", async () => {
  await start({ id: "", text })
  await vi.waitFor(() => expect(input.value).toBe(""))
  expect(api.promptConnection).toHaveBeenCalledOnce()
  expect(api.createNewChat).toHaveBeenCalledExactlyOnceWith("generation", "", "", "")
  expect(api.sendWithFiles).toHaveBeenCalledExactlyOnceWith("generation", "new", text, expect.any(String), [], [])
  expect(api.applyChatOption).not.toHaveBeenCalled()
  expect(api.send).not.toHaveBeenCalled()
})

it("工作区和预设同时失效，保留原工作目录，按主机确认的会话发送一次", async () => {
  api.createNewChat.mockResolvedValueOnce({
    sessionId: "replacement",
    workspaceFallback: true,
    missingPreset: "minimal",
    usedPreset: "writer",
    usedPresetName: "写作",
  })
  await start({ id: "", text, setup: { preset: "minimal" } }, "", false)
  const directory = chat.root.querySelector<HTMLInputElement>(".directory input")!
  directory.value = "/notes"
  directory.dispatchEvent(new Event("input"))
  chat.setWorkspace("removed", "Removed")
  input.form!.requestSubmit()
  await vi.waitFor(() => expect(input.value).toBe(""))
  expect(api.createNewChat).toHaveBeenCalledExactlyOnceWith("generation", "/notes", "removed", "minimal")
  expect(api.sendWithFiles).toHaveBeenCalledExactlyOnceWith("generation", "replacement", text, expect.any(String), [], [])
  const notice = document.querySelector("#notice")!.textContent
  expect(notice).toContain("原工作目录")
  expect(notice).toContain("预设「minimal」不可用，已使用「写作」。")
})

it("主机默认预设失效时使用已确认的替代预设，提示过滤敏感内容", async () => {
  api.createNewChat.mockResolvedValueOnce({ sessionId: "s", usedPreset: "simple", usedPresetName: "Authorization: Bearer hidden" })
  await start({ id: "", text })
  await vi.waitFor(() => expect(api.sendWithFiles).toHaveBeenCalledOnce())
  const notice = document.querySelector("#notice")!.textContent
  expect(notice).toContain("默认预设不可用")
  expect(notice).not.toContain("hidden")
})

it.each([undefined, { preset: "minimal" }])("新对话在选中工作区首发并确认预设 %j", async option => {
  await start({ id: "", text, setup: option }, "project")
  await vi.waitFor(() => expect(api.sendWithFiles).toHaveBeenCalledOnce())
  expect(api.createNewChat).toHaveBeenCalledExactlyOnceWith(
    "generation",
    "",
    "project",
    option?.preset || "",
  )
  expect(api.sendWithFiles).toHaveBeenCalledWith("generation", "new", text, expect.any(String), [], [])
})

it("核对主机时工作区切换保留原稿并停止本次发送", async () => {
  let ready!: (connection: string) => void
  api.promptConnection.mockReturnValueOnce(new Promise<string>(resolve => (ready = resolve)))
  await start({ id: "", text }, "project")
  await vi.waitFor(() => expect(api.promptConnection).toHaveBeenCalledOnce())
  const directory = chat.root.querySelector<HTMLInputElement>(".directory input")!
  expect(directory.value).toBe("Selected project")
  expect(directory.disabled).toBe(true)
  chat.setWorkspace("", "")
  expect(directory.disabled).toBe(false)
  ready("generation")
  await vi.waitFor(() => expect(input.readOnly).toBe(false))
  expect(input.value).toBe(text)
  expect(api.createNewChat).not.toHaveBeenCalled()
  noDelivery()
})

it("工作区首条主机指令等待所建会话的快照", async () => {
  await start({ id: "", text: "/plan off" }, "project")
  await vi.waitFor(() => expect(api.watch).toHaveBeenCalledWith("new", -1, "owner"))
  expect(api.createNewChat).toHaveBeenCalledExactlyOnceWith("generation", "", "project", "")
  noDelivery()
  emit({ type: "snapshot", sessionId: "new", scope: "current", messages: [] })
  await vi.waitFor(() => expect(input.value).toBe(""))
  expect(api.executeCommand).toHaveBeenCalledExactlyOnceWith("new", "current", "/plan off")
})

it("偏好未就绪时禁止首发，恢复后只用已选工作区，切回全部对话仍保留手填目录", async () => {
  await start({ id: "", text: "" })
  const directory = chat.root.querySelector<HTMLInputElement>(".directory input")!
  directory.value = "/notes"
  directory.dispatchEvent(new Event("input"))
  chat.setWorkspace("", "正在同步工作区…", true)
  input.value = text
  input.dispatchEvent(new Event("input"))
  const submit = input.form!.querySelector<HTMLButtonElement>("button[type=submit]")!
  expect(submit.disabled).toBe(true)
  input.form!.requestSubmit()
  noDelivery()
  chat.setWorkspace("project", "Selected project")
  expect(submit.disabled).toBe(false)
  chat.setWorkspace("", "")
  expect(directory.value).toBe("/notes")
  chat.setWorkspace("project", "Selected project")
  input.form!.requestSubmit()
  await vi.waitFor(() => expect(api.sendWithFiles).toHaveBeenCalledOnce())
  expect(api.createNewChat).toHaveBeenCalledExactlyOnceWith("generation", "/notes", "project", "")
})
