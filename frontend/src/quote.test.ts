// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import type { ChatEvent, Message } from "./api"
import { Chat } from "./chat"
import { normalizeQuote, quoteLine, splitQuote, withQuote } from "./quote"

const api = vi.hoisted(() => ({
  onChat: vi.fn(),
  watch: vi.fn(),
  unwatch: vi.fn(),
  inbox: vi.fn(),
  commands: vi.fn(),
  executeCommand: vi.fn(),
  forkPrompt: vi.fn(),
  send: vi.fn(),
  sendWithFiles: vi.fn(),
  loadDrafts: vi.fn(),
  saveDrafts: vi.fn(),
  saveLastSession: vi.fn(),
  createNewChat: vi.fn(),
  applyChatOption: vi.fn(),
  promptConnection: vi.fn(),
}))
vi.mock("./api", () => ({ api, subscribe: () => vi.fn(), rpc: async () => null }))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({}))

const navigate = vi.fn()
let emit: (event: ChatEvent) => void
let chat: Chat
let input: HTMLTextAreaElement
const question: Message = { seq: 2, role: "user", text: "> 原来的引用\n\n我的问题" }
const answer: Message = { seq: 4, role: "assistant", text: "这个**片段**\n\n第二段", forkSeq: 5 }
const button = (selector: string) => chat.root.querySelector<HTMLButtonElement>(selector)!
const chip = () => chat.root.querySelector(".quote-chip")
function snapshot(messages = [question, answer], subagent = false) {
  emit({ type: "snapshot", sessionId: chat.sessionID, scope: "scope", messages, subagent })
}
function type(text: string) {
  input.value = text
  input.dispatchEvent(new Event("input"))
}
function send() {
  input.form!.requestSubmit()
}

beforeEach(() => {
  vi.resetAllMocks()
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
    },
  )
  api.onChat.mockImplementation(fn => (emit = fn))
  api.inbox.mockResolvedValue({ supported: true, scope: "scope", items: [] })
  api.loadDrafts.mockResolvedValue({ scope: "owner", texts: [] })
  chat = new Chat(vi.fn(), vi.fn(), vi.fn(), navigate)
  chat.bindConnection(Promise.resolve("owner"))
  document.body.innerHTML = '<div id="notice"></div>'
  document.body.append(chat.root)
  input = chat.root.querySelector("textarea")!
})

afterEach(() => chat.reset())

it("引用协议按 Unicode 码点限长并保留 Markdown 段落，只拆开头连续的引文", () => {
  expect(normalizeQuote(" a \r\nb\r\n\n\nc \n")).toBe("a\nb\n\nc")
  const long = "字".repeat(1199) + "🌊"
  expect(normalizeQuote(long)).toBe(long)
  expect(normalizeQuote(long + "尾")).toBe(long + "…")
  expect(quoteLine("## 原因\n- 是**超时重试**\n- `retry` 多了一次")).toBe("原因 是超时重试 retry 多了一次")
  const message = withQuote("第一行\n\n第三行", " 为什么？ ")
  expect(message).toBe("> 第一行\n>\n> 第三行\n\n为什么？")
  expect(splitQuote(message)).toEqual({ quote: "第一行\n\n第三行", body: "为什么？" })
  expect(splitQuote("   >一次\r\n正文")).toEqual({ quote: "一次", body: "正文" })
  expect(splitQuote("> 只有引文")).toEqual({ quote: "只有引文", body: "" })
  expect(splitQuote("正文\n> 引文")).toEqual({ quote: "", body: "正文\n> 引文" })
  expect(withQuote("", " 原样 ")).toBe(" 原样 ")
  expect(withQuote(" 段落 ", "")).toBe("> 段落")
})

it("引用自己仅取正文，引用回答支持局部选区和移除，不引用工具或只读消息", () => {
  chat.open("a")
  snapshot([question, answer, { role: "tool", seq: 6, text: "结果" }, { role: "system", seq: 7, text: "提示" }])
  expect(chat.root.querySelectorAll(".quote-message")).toHaveLength(2)
  expect(chat.root.querySelector(".user .quote-line")!.textContent).toBe("原来的引用")
  button(".user .quote-message").click()
  expect(chip()!.textContent).toBe("我的问题")
  expect(document.activeElement).toBe(input)
  expect(chat.hasDrafts).toBe(true)
  expect(button("button[type=submit]").disabled).toBe(true)
  const range = document.createRange()
  range.selectNodeContents(chat.root.querySelector(".assistant .markdown strong")!)
  const selection = window.getSelection()!
  selection.removeAllRanges()
  selection.addRange(range)
  button(".assistant .quote-message").click()
  expect(chip()!.textContent).toBe("片段")
  expect(chip()!.querySelector(".quote-line")!.getAttribute("aria-label")).toContain("片段")
  button(".quote-chip button").click()
  expect(chip()).toBeNull()
  const stale = button(".assistant .quote-message")
  snapshot([question, answer], true)
  expect(button(".quote-message")).toBeNull()
  stale.click()
  expect(chip()).toBeNull()
  expect(chat.hasDrafts).toBe(false)
})

it("引文仅暂存于所属会话，不写草稿库，切换主机后相同 ID 也不恢复", async () => {
  chat.bindDrafts(true)
  await chat.resumeDrafts()
  chat.open("a")
  snapshot()
  button(".user .quote-message").click()
  type("追问")
  await chat.flushDrafts()
  expect(api.saveDrafts).toHaveBeenCalledExactlyOnceWith("owner", [{ id: "a", text: "追问" }])
  chat.open("b")
  expect(chip()).toBeNull()
  snapshot()
  button(".assistant .quote-message").click()
  chat.open("a")
  expect(chip()!.textContent).toBe("我的问题")
  expect(input.value).toBe("追问")
  chat.reset()
  chat.open("a")
  expect(chip()).toBeNull()
  expect(input.value).toBe("")
})

it("选中引文后不触发斜杠指令，失败保留整条草稿，重试复用回执，成功清空", async () => {
  chat.open("a")
  snapshot()
  button(".assistant .quote-message").click()
  type("/new")
  expect(chat.root.querySelector<HTMLElement>(".slash")!.hidden).toBe(true)
  api.send.mockRejectedValueOnce(new Error("dsh/disconnected"))
  send()
  await vi.waitFor(() => expect(input.readOnly).toBe(false))
  expect(api.send).toHaveBeenCalledExactlyOnceWith(
    "a",
    "> 这个**片段**\n>\n> 第二段\n\n/new",
    expect.any(String),
    [],
  )
  expect(api.commands).not.toHaveBeenCalled()
  expect(navigate).not.toHaveBeenCalled()
  expect(input.value).toBe("/new")
  expect(chip()).toBeTruthy()
  send()
  await vi.waitFor(() => expect(input.value).toBe(""))
  expect(api.send.mock.calls[1]).toEqual(api.send.mock.calls[0])
  expect(chip()).toBeNull()
})

it("编辑分叉恢复引用条和正文，去掉旧应用注记，遮挡后的内容用于引用和发送", async () => {
  const sample = "example".repeat(4)
  chat.open("a")
  snapshot([{ ...question, text: "<dsh-note>hidden</dsh-note>\n> password=" + sample + "\n\n正文" }, answer])
  api.forkPrompt.mockResolvedValue({ sessionId: "edit", leftQueued: 0 })
  button(".edit-prompt").click()
  await vi.waitFor(() => expect(chat.sessionID).toBe("edit"))
  expect(input.value).toBe("正文")
  expect(chip()!.textContent).toContain("••••••")
  expect(chat.root.textContent).not.toContain(sample)
  type("新问题")
  send()
  await vi.waitFor(() => expect(api.send).toHaveBeenCalledOnce())
  expect(api.send.mock.calls[0][1]).toBe("> password=••••••\n\n新问题")
})

it.each(["问题", "/plan"])("首次应用模型期间新增引文，%s 需再次确认才作为普通消息投递", async text => {
  let finish!: () => void
  const setup = { provider: "test", model: "basic" }
  api.loadDrafts.mockResolvedValue({ scope: "owner", texts: [{ id: "", text, setup }] })
  api.createNewChat.mockResolvedValue({ sessionId: "new" })
  api.promptConnection.mockResolvedValue("generation")
  api.applyChatOption.mockReturnValueOnce(new Promise<void>(resolve => (finish = resolve)))
  chat.bindDrafts(true)
  await chat.resumeDrafts()
  send()
  await vi.waitFor(() => expect(api.applyChatOption).toHaveBeenCalledOnce())
  snapshot()
  button(".user .quote-message").click()
  finish()
  await vi.waitFor(() => expect(input.readOnly).toBe(false))
  expect(input.value).toBe(text)
  expect(chip()!.textContent).toBe("我的问题")
  expect(api.executeCommand).not.toHaveBeenCalled()
  expect(api.send).not.toHaveBeenCalled()
  expect(api.sendWithFiles).not.toHaveBeenCalled()
  send()
  await vi.waitFor(() => expect(api.send).toHaveBeenCalledOnce())
  expect(api.send.mock.calls[0][1]).toBe("> 我的问题\n\n" + text)
  expect(api.createNewChat).toHaveBeenCalledOnce()
  expect(api.applyChatOption).toHaveBeenCalledOnce()
})

it.each(["移除", "替换", "不变"])("等待模型设置时引文%s，只有原意未变才立即投递", async action => {
  let finish!: () => void
  api.promptConnection.mockResolvedValue("generation")
  api.applyChatOption.mockReturnValue(new Promise<void>(resolve => (finish = resolve)))
  api.loadDrafts.mockResolvedValue({
    scope: "owner",
    texts: [{ id: "a", text: "追问", setup: { provider: "test", model: "basic" } }],
  })
  chat.bindDrafts(true)
  await chat.resumeDrafts()
  chat.open("a")
  snapshot()
  button(".assistant .quote-message").click()
  send()
  await vi.waitFor(() => expect(api.applyChatOption).toHaveBeenCalledOnce())
  if (action === "移除") button(".quote-chip button").click()
  if (action === "替换") button(".user .quote-message").click()
  finish()
  await vi.waitFor(() => expect(input.readOnly).toBe(false))
  if (action === "不变") {
    expect(api.sendWithFiles).toHaveBeenCalledExactlyOnceWith(
      "generation",
      "a",
      "> 这个**片段**\n>\n> 第二段\n\n追问",
      expect.any(String),
      [],
      [],
    )
    expect(chip()).toBeNull()
  } else {
    expect(input.value).toBe("追问")
    expect(api.sendWithFiles).not.toHaveBeenCalled()
    expect(api.send).not.toHaveBeenCalled()
    send()
    await vi.waitFor(() => expect(api.send).toHaveBeenCalledOnce())
    expect(api.send.mock.calls[0][1]).toBe(action === "移除" ? "追问" : "> 我的问题\n\n追问")
  }
})

it("重答复用完整原提问，投递期间不接受替换，失败后可从引用条继续编辑", async () => {
  let reject!: (error: Error) => void
  api.send.mockReturnValueOnce(new Promise<void>((_, fail) => (reject = fail)))
  api.forkPrompt.mockResolvedValue({ sessionId: "again", leftQueued: 0 })
  chat.open("a")
  const original = "  > 旧引文\r\n\r\n/new"
  snapshot([{ ...question, text: original }, answer])
  await vi.waitFor(() => expect(button(".regenerate")).toBeTruthy())
  button(".regenerate").click()
  await vi.waitFor(() => expect(api.send).toHaveBeenCalledOnce())
  expect(api.send.mock.calls[0][1]).toBe(original)
  expect(button(".quote-chip button").disabled).toBe(true)
  expect(navigate).not.toHaveBeenCalled()
  reject(new Error("dsh/disconnected"))
  await vi.waitFor(() => expect(input.readOnly).toBe(false))
  expect(input.value).toBe("/new")
  expect(chip()!.textContent).toBe("旧引文")
  type("新消息")
  send()
  await vi.waitFor(() => expect(api.send).toHaveBeenCalledTimes(2))
  expect(api.send.mock.calls[1][1]).toBe("> 旧引文\n\n新消息")
})
