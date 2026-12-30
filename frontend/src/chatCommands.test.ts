// @vitest-environment jsdom
import { beforeEach, expect, it, vi } from "vitest"
import type { ChatEvent, Message } from "./api"
import { Chat } from "./chat"

const api = vi.hoisted(() => ({
  watch: vi.fn(),
  unwatch: vi.fn(),
  history: vi.fn(),
  inbox: vi.fn(async () => ({ items: [] })),
  onChat: vi.fn(),
  commands: vi.fn(),
  executeCommand: vi.fn(),
  compaction: vi.fn(),
  send: vi.fn(),
  promptConnection: vi.fn(),
  createNewChat: vi.fn(),
}))
vi.mock("./api", () => ({ api, subscribe: () => vi.fn(), rpc: async () => null }))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({}))
const review = vi.hoisted(() => vi.fn())
vi.mock("./export", () => ({ reviewExport: review }))
const navigate = vi.fn()
const notice = (seq: number, text: string, commandKind?: string, commandId = "plan-1"): Message => ({
  role: "command",
  seq,
  commandId,
  text,
  commandKind,
})
const result = { commandId: "plan-1", kind: "success", text: "Plan mode off." }
let chat: Chat
let emit: (event: ChatEvent) => void
let input: HTMLTextAreaElement
function snapshot(messages: Message[] = [], more = false) {
  emit({
    sessionId: "s",
    type: "snapshot",
    messages,
    scope: "scope",
    cursor: messages.at(-1)?.seq ?? 0,
    beforeSeq: messages[0]?.seq,
    hasMore: more,
  })
}
function enter(text: string) {
  input.focus()
  input.value = text
  input.dispatchEvent(new Event("input"))
  input.form!.requestSubmit()
}
function append(message: Message) {
  emit({ type: "append", sessionId: "s", message })
}
function commands() {
  return chat.root.querySelectorAll(".history .command")
}

beforeEach(() => {
  vi.resetAllMocks()
  api.promptConnection.mockResolvedValue("owner")
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
    },
  )
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function (value) {
    this.returnValue = value || ""
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
  document.body.innerHTML = '<div id="notice"></div>'
  api.onChat.mockImplementation(fn => (emit = fn))
  api.commands.mockResolvedValue(
    ["plan", "goal", "permission", "feedback"].map(name => ({ name, takesInput: true })),
  )
  api.executeCommand.mockResolvedValue(result)
  chat = new Chat(vi.fn(), vi.fn(), vi.fn(), navigate)
  chat.bindConnection(Promise.resolve("owner"))
  document.body.append(chat.root)
  input = chat.root.querySelector("textarea")!
})

it.each(["回执先到", "日志先到"])("%s 时按命令 ID 归并，已有流式回复不受影响", async order => {
  chat.open("s")
  snapshot()
  let complete!: (reply: typeof result) => void
  api.executeCommand.mockReturnValueOnce(
    new Promise(resolve => {
      complete = resolve
    }),
  )
  enter("/plan off")
  await vi.waitFor(() => expect(api.executeCommand).toHaveBeenCalledExactlyOnceWith("s", "scope", "/plan off"))
  emit({ type: "draft", sessionId: "s", message: { seq: -1, role: "assistant", text: "正在生成" } })
  if (order === "回执先到") {
    complete(result)
    await vi.waitFor(() => expect(commands()[0]?.textContent).toContain(result.text))
  }
  append(notice(1, "/plan off"))
  expect(commands()).toHaveLength(1)
  if (order === "回执先到") expect(commands()[0].textContent).toContain(result.text)
  append(notice(2, result.text, "success"))
  if (order === "日志先到") complete(result)
  await vi.waitFor(() => expect(input.value).toBe(""))
  expect(commands()).toHaveLength(1)
  expect(commands()[0].textContent).toContain("/plan off")
  expect(commands()[0].textContent).toContain(result.text)
  expect(chat.root.querySelector(".streaming")?.textContent).toContain("正在生成")
  expect(api.send).not.toHaveBeenCalled()
})

it("跨页命令按 run 排序，完成事件不单独占位，命令输出不进入回放", async () => {
  chat.open("s")
  const message = { seq: 4, role: "user", text: "介绍项目" }
  snapshot([notice(3, "old failure", "error"), message], true)
  expect(commands()).toHaveLength(0)
  api.history.mockResolvedValue({ messages: [notice(1, "/goal edit")], hasMore: false, beforeSeq: 1 })
  chat.root.querySelector<HTMLButtonElement>(".older")!.click()
  await vi.waitFor(() => expect(commands()).toHaveLength(1))
  expect(commands()[0].textContent).toContain("old failure")
  expect(commands()[0].classList.contains("failed")).toBe(true)
  expect(commands()[0].nextElementSibling?.textContent).toContain("介绍项目")
  append(notice(5, "/goal edit", undefined, "plan-2"))
  expect(commands()[1].textContent).toContain("正在运行")
  append(notice(6, "", "success", "plan-2"))
  chat.relabel()
  expect(commands()[1].textContent).toContain("已完成")
  chat.export("example")
  expect(review).toHaveBeenCalledWith("example", [message], false)
})

it("新对话只在收到首个所属快照后提交指令", async () => {
  api.createNewChat.mockResolvedValue({ sessionId: "s" })
  enter("/plan off")
  await vi.waitFor(() => expect(api.watch).toHaveBeenCalledWith("s", -1, "owner"))
  expect(api.executeCommand).not.toHaveBeenCalled()
  emit({ type: "reset", sessionId: "s" })
  snapshot()
  await vi.waitFor(() => expect(api.executeCommand).toHaveBeenCalledExactlyOnceWith("s", "scope", "/plan off"))
  expect(api.send).not.toHaveBeenCalled()
})

it.each(["切换", "隐藏", "断线"])("新对话同步时%s，迟到的快照不触发指令", async action => {
  api.createNewChat.mockResolvedValue({ sessionId: "s" })
  enter("/plan")
  await vi.waitFor(() => expect(api.watch).toHaveBeenCalled())
  if (action === "切换") chat.open("other")
  if (action === "隐藏") chat.leaveForeground()
  if (action === "断线") emit({ type: "disconnected", sessionId: "s" })
  snapshot()
  await vi.waitFor(() => expect(input.readOnly).toBe(false))
  expect(api.executeCommand).not.toHaveBeenCalled()
  expect(api.send).not.toHaveBeenCalled()
})

it("丢失回执不转换为消息，不在重连后重放", async () => {
  chat.open("s")
  snapshot()
  api.executeCommand.mockRejectedValueOnce(new Error("dsh/command-outcome-unknown"))
  enter("/goal")
  await vi.waitFor(() =>
    expect(chat.root.querySelector(".composer .problem")?.textContent).toContain("不要重复提交"),
  )
  expect(input.value).toBe("/goal")
  chat.resume()
  snapshot()
  expect(api.executeCommand).toHaveBeenCalledOnce()
  expect(api.send).not.toHaveBeenCalled()
})

it.each(["permission", "feedback"])("取消 /%s 不写入主机，确认后执行一次", async name => {
  chat.open("s")
  snapshot()
  const line = "/" + name + " example"
  enter(line)
  await vi.waitFor(() => expect(document.querySelector("dialog[open]")).toBeTruthy())
  expect(api.executeCommand).not.toHaveBeenCalled()
  document.querySelector<HTMLDialogElement>("dialog")!.close()
  await vi.waitFor(() => expect(input.readOnly).toBe(false))
  expect(input.value).toBe(line)
  enter(line)
  await vi.waitFor(() => expect(document.querySelector("dialog[open]")).toBeTruthy())
  document.querySelector<HTMLButtonElement>("dialog .primary")!.click()
  await vi.waitFor(() => expect(api.executeCommand).toHaveBeenCalledExactlyOnceWith("s", "scope", line))
  expect(commands()[0]?.textContent).not.toContain("example")
})

it("确认反馈时切到后台，保留草稿且不提交", async () => {
  chat.open("s")
  snapshot()
  enter("/feedback example")
  await vi.waitFor(() => expect(document.querySelector("dialog[open]")).toBeTruthy())
  const hidden = vi.spyOn(document, "hidden", "get").mockReturnValue(true)
  try {
    chat.leaveForeground()
    document.querySelector<HTMLButtonElement>("dialog .primary")!.click()
    await vi.waitFor(() => expect(input.readOnly).toBe(false))
    expect(input.value).toBe("/feedback example")
    expect(api.executeCommand).not.toHaveBeenCalled()
    expect(api.send).not.toHaveBeenCalled()
  } finally {
    hidden.mockRestore()
  }
})

it("主机收到的反馈与确认时展示的脱敏文字一致", async () => {
  chat.open("s")
  snapshot()
  enter("/feedback example password=private-example")
  await vi.waitFor(() => expect(document.querySelector("dialog[open]")).toBeTruthy())
  const preview = document.querySelector("dialog pre")!.textContent
  expect(preview).toBe("/feedback example password=••••••")
  document.querySelector<HTMLButtonElement>("dialog .primary")!.click()
  await vi.waitFor(() => expect(api.executeCommand).toHaveBeenCalledExactlyOnceWith("s", "scope", preview))
  expect(api.send).not.toHaveBeenCalled()
})

it("应用导航指令只操作本地窗口，技能和未识别文字进入普通输入", async () => {
  chat.open("s")
  snapshot()
  enter("/features")
  await vi.waitFor(() => expect(navigate).toHaveBeenCalledExactlyOnceWith("features"))
  await vi.waitFor(() => expect(input.readOnly).toBe(false))
  api.commands.mockResolvedValue([{ name: "recipe", skill: true }])
  emit({ type: "commands", sessionId: "s" })
  enter("/recipe example")
  await vi.waitFor(() => expect(api.send).toHaveBeenCalledWith("s", "/recipe example", expect.any(String), []))
  expect(api.executeCommand).not.toHaveBeenCalled()
})

function openCompact(cloud: boolean) {
  api.commands.mockResolvedValue([{ name: "compact" }])
  api.executeCommand.mockResolvedValue({ commandId: "compact-1", kind: "success", text: "Compacted." })
  api.compaction.mockResolvedValueOnce({ state: "idle" })
  chat.setCloud(cloud)
  chat.open("s")
  snapshot()
}

it("远程 /compact 启动异步压缩并显示进度，不再执行同步指令", async () => {
  openCompact(true)
  api.compaction.mockResolvedValueOnce({ state: "running" })
  try {
    enter("/compact")
    await vi.waitFor(() =>
      expect(chat.root.querySelector(".compact-status")?.textContent).toContain("正在压缩上下文"),
    )
    expect(api.compaction.mock.calls).toEqual([
      ["s", "scope", "resume"],
      ["s", "scope", "start"],
    ])
    expect(input.value).toBe("")
    expect(api.executeCommand).not.toHaveBeenCalled()
    expect(api.send).not.toHaveBeenCalled()
  } finally {
    chat.leaveForeground()
  }
})

it("远程主机明确表示不支持异步压缩时只执行一次普通 /compact", async () => {
  openCompact(true)
  api.compaction.mockResolvedValueOnce({ state: "unsupported" })
  enter("/compact")
  await vi.waitFor(() => expect(api.executeCommand).toHaveBeenCalledExactlyOnceWith("s", "scope", "/compact"))
  expect(api.compaction).toHaveBeenLastCalledWith("s", "scope", "start")
  expect(api.send).not.toHaveBeenCalled()
})

it("切换会话后收到旧主机的 unsupported，不把压缩回退到新会话", async () => {
  openCompact(true)
  let resolve!: (value: { state: string }) => void
  api.compaction.mockReturnValueOnce(new Promise(done => (resolve = done)))
  enter("/compact")
  await vi.waitFor(() => expect(api.compaction).toHaveBeenLastCalledWith("s", "scope", "start"))
  chat.open("other")
  resolve({ state: "unsupported" })
  await new Promise(done => setTimeout(done, 0))
  expect(chat.sessionID).toBe("other")
  expect(api.executeCommand).not.toHaveBeenCalled()
  expect(api.send).not.toHaveBeenCalled()
})

it("远程压缩启动结果不明时不回退，避免重复提交", async () => {
  openCompact(true)
  api.compaction.mockResolvedValueOnce({ state: "unconfirmed", pending: true })
  enter("/compact")
  await vi.waitFor(() => expect(chat.root.querySelector(".compact-status")?.textContent).toContain("暂时无法确认"))
  expect(api.compaction).toHaveBeenLastCalledWith("s", "scope", "start")
  expect(api.executeCommand).not.toHaveBeenCalled()
  expect(api.send).not.toHaveBeenCalled()
})

it.each([
  { cloud: true, line: "/compact keep recent context" },
  { cloud: false, line: "/compact" },
])("cloud=$cloud 时 $line 走普通命令，不启动异步任务", async ({ cloud, line }) => {
  openCompact(cloud)
  enter(line)
  await vi.waitFor(() => expect(api.executeCommand).toHaveBeenCalledExactlyOnceWith("s", "scope", line))
  expect(api.compaction.mock.calls).toEqual(cloud ? [["s", "scope", "resume"]] : [])
  expect(api.send).not.toHaveBeenCalled()
})

it("远程连接隐藏 /export，手动输入被应用拒绝后保留草稿，不向主机发送", async () => {
  openCompact(true)
  input.focus()
  input.value = "/"
  input.dispatchEvent(new Event("input"))
  const names = () => [...chat.root.querySelectorAll(".slash code")].map(node => node.textContent)
  await vi.waitFor(() => expect(names()).toContain("/compact"))
  expect(names()).not.toContain("/export")
  navigate.mockImplementationOnce(() => {
    throw new Error("当前连接不支持导出会话日志。")
  })
  enter("/export")
  await vi.waitFor(() =>
    expect(chat.root.querySelector(".composer .problem")?.textContent).toContain("不支持导出"),
  )
  expect(navigate).toHaveBeenCalledExactlyOnceWith("export")
  expect(input.value).toBe("/export")
  expect(api.executeCommand).not.toHaveBeenCalled()
  expect(api.send).not.toHaveBeenCalled()
})
