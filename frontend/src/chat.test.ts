// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from "vitest"
import type { ChatEvent } from "./api"
import { Chat } from "./chat"
import { connectPage } from "./connect"
import * as ui from "./ui"
import type { ToolContext } from "./shell"

const api = vi.hoisted(() => ({
  watch: vi.fn(),
  loadDrafts: vi.fn(),
  saveDrafts: vi.fn(),
  saveLastSession: vi.fn(),
  inbox: vi.fn(async () => ({ items: [] })),
  unwatch: vi.fn(),
  promptConnection: vi.fn(),
  createNewChat: vi.fn(),
  send: vi.fn(),
  sendWithFiles: vi.fn(),
  respond: vi.fn(),
  history: vi.fn(),
  onChat: vi.fn(),
}))
const subscribe = vi.hoisted(() => vi.fn())
const rpc = vi.hoisted(() => vi.fn(async () => null as unknown))
vi.mock("./api", () => ({ api, subscribe, rpc }))
const translation = vi.hoisted(() => ({ TranslationLimits: vi.fn(), TranslateReasoning: vi.fn() }))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => translation)

let emit: (event: ChatEvent) => void
let chat: Chat

function find<T extends HTMLElement = HTMLButtonElement>(selector: string) {
  return chat.root.querySelector<T>(selector)!
}

function type(text: string) {
  const area = find<HTMLTextAreaElement>("textarea")
  area.value = text
  area.dispatchEvent(new Event("input"))
  return area
}

beforeEach(() => {
  vi.resetAllMocks()
  api.promptConnection.mockResolvedValue("owner")
  subscribe.mockImplementation(() => vi.fn())
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
    },
  )
  api.onChat.mockImplementation(fn => {
    emit = fn
  })
  chat = new Chat(vi.fn(), vi.fn(), vi.fn())
  chat.bindConnection(Promise.resolve("owner"))
  document.body.replaceChildren(chat.root)
})

describe("会话同步", () => {
  it("普通历史中的伙伴会话仍提示在记忆所属设备上打开", () => {
    chat.open("room")
    emit({ type: "disconnected", sessionId: "room", text: "companion/phone-bound" })
    expect(chat.root.textContent).toContain("请在原设备上继续")
    expect(api.send).not.toHaveBeenCalled()
  })

  it("同名会话换机不等旧订阅，旧请求失败也不打断新会话", async () => {
    let reject!: (error: Error) => void
    api.watch.mockImplementationOnce(() => new Promise((_, fail) => (reject = fail)))
    chat.open("same")
    await vi.waitFor(() => expect(api.watch).toHaveBeenCalledWith("same", -1, "owner"))
    chat.open("")
    chat.bindConnection(Promise.resolve("new"))
    chat.open("same")
    await vi.waitFor(() => expect(api.watch).toHaveBeenLastCalledWith("same", -1, "new"))
    reject(new Error("old watch failed"))
    await new Promise(resolve => setTimeout(resolve, 0))
    expect(chat.root.textContent).not.toContain("old watch failed")
    expect(api.unwatch).not.toHaveBeenCalled()
    chat.open("")
    await vi.waitFor(() => expect(api.unwatch).toHaveBeenCalledExactlyOnceWith("new"))
  })

  it("旧主机身份迟到时不重复订阅新主机的同名会话", async () => {
    let finish!: (value: string) => void
    chat.bindConnection(new Promise(resolve => (finish = resolve)))
    chat.open("same")
    await Promise.resolve()
    chat.bindConnection(Promise.resolve("new"))
    chat.resume()
    await vi.waitFor(() => expect(api.watch).toHaveBeenCalledWith("same", -1, "new"))
    finish("old")
    await new Promise(resolve => setTimeout(resolve, 0))
    expect(api.watch).toHaveBeenCalledOnce()
  })

  it("主机快捷文本只写入当前草稿，换会话移除旧按钮并丢弃迟到更新", () => {
    chat.open("a")
    emit({ type: "snapshot", sessionId: "a", scope: "first" })
    const update = subscribe.mock.calls.find(([topic]) => topic === "chatUI")![2]
    const config = { quickActions: [{ label: "核对", text: "请核对" }] }
    update(config)
    const input = type("原文")
    const item = find(".chat-quick-actions button")
    item.click()
    expect(input.value.trim()).toBe("原文 请核对")
    expect(api.send).not.toHaveBeenCalled()
    chat.open("b")
    emit({ type: "snapshot", sessionId: "b", scope: "second" })
    update(config)
    item.click()
    expect(input.value).toBe("")
    expect(find(".chat-quick-actions button")).toBeNull()
  })

  it("按当前主机只隐藏回合摘要或其中的用量，旧订阅不能修改新对话", () => {
    chat.open("a")
    const snapshot = {
      type: "snapshot" as const,
      messages: [{ seq: 2, role: "assistant" as const, text: "answer" }],
      turns: [
        { start: true, completed: false, turn: 1, seq: 1, time: 100 },
        { start: false, completed: true, turn: 1, seq: 3, time: 1200 },
      ],
      marks: [
        {
          seq: 2,
          time: 1050,
          kind: "assistant/message",
          first: 550,
          usage: { input: 10, read: 0, write: 0, output: 20, reasoning: 0 },
        },
      ],
    }
    const target = { sessionId: "a", scope: "first" }
    emit({ ...snapshot, ...target })
    const note = () => find(".turn-footnote")
    const message = find(".message")
    expect(note().textContent).toContain("30 tokens")
    const [topic, args, update] = subscribe.mock.calls[0]
    expect(topic).toBe("chatUI")
    expect(args).toEqual(target)
    update({ tokenCount: true })
    expect(note().textContent).toBe("1.1 秒 · 1 步")
    expect(note().getAttribute("aria-label")).not.toContain("tokens")
    update({ turnFooter: true })
    expect(note()).toBeNull()
    expect(find(".message")).toBe(message)
    const cancel = subscribe.mock.results[0].value
    chat.open("b")
    expect(cancel).toHaveBeenCalledOnce()
    emit({ ...snapshot, sessionId: "b", scope: "second" })
    update({ turnFooter: true })
    expect(note().textContent).toContain("30 tokens")
    emit({ type: "reset", sessionId: "b" })
    const index = subscribe.mock.calls.findIndex(
      ([name, options]) => name === "chatUI" && options.sessionId === "b",
    )
    expect(subscribe.mock.results[index].value).toHaveBeenCalledOnce()
  })

  it("按当前会话加载目标，隐藏时取消订阅，恢复后重新核对", async () => {
    chat.open("a")
    const target = { sessionId: "a", scope: "current" }
    const goal = {
      id: "g",
      revision: 3,
      phase: "active",
      objective: "检查窗口",
      roundsStarted: 1,
      maxGoalRounds: 9,
    }
    rpc.mockResolvedValueOnce(goal)
    emit({ ...target, type: "snapshot", todos: [{ content: "翻页", status: "pending" }] })
    const dock = find(".goal-dock")
    await vi.waitFor(() => expect(dock.hidden).toBe(false))
    expect(dock.textContent).toContain("检查窗口")
    expect(find(".todo-dock").hidden).toBe(false)
    expect(rpc).toHaveBeenCalledWith("goals/get", { agentId: "a", scope: "current" })
    const index = subscribe.mock.calls.findIndex(([name]) => name === "goal")
    const update = subscribe.mock.calls.find(([name]) => name === "chatUI")![2]
    update({ goalBar: true })
    expect(subscribe.mock.results[index].value).toHaveBeenCalledOnce()
    expect(dock.hidden).toBe(true)
    rpc.mockResolvedValueOnce({ ...goal, revision: 4, phase: "paused" })
    update({})
    await vi.waitFor(() => expect(dock.textContent).toContain("已暂停"))
    chat.open("b")
    expect(dock.hidden).toBe(true)
    expect(dock.textContent).toBe("")
  })

  it("仅当前订阅的完整回合追加一次交付文件，切换会话后清空", () => {
    chat.open("a")
    const target = { sessionId: "a", scope: "current" }
    const artifacts = [{ turn: 1, endSeq: 6, files: [{ path: "report.pdf", origin: "delivered" }] }]
    emit({ ...target, type: "snapshot", running: true, messages: [{ role: "assistant", text: "done", seq: 5 }] })
    emit({ ...target, type: "status", scope: "expired", running: false, artifacts })
    emit({ ...target, type: "status", running: true, artifacts })
    expect(find(".artifact-card")).toBeNull()
    emit({ ...target, type: "status", running: false, artifacts })
    emit({ ...target, type: "status", running: false, artifacts })
    expect(chat.root.querySelectorAll(".artifact-card")).toHaveLength(1)
    expect(find(".artifact-file").textContent).toContain("report.pdf")
    expect(chat.artifactsButton.hidden).toBe(false)
    chat.open("b")
    expect(find(".artifact-card")).toBeNull()
    expect(chat.artifactsButton.hidden).toBe(true)
  })

  it("同步显示设置时保留正文、待办与流式更新，恢复思考时不自动展开", () => {
    chat.open("a")
    const target = { sessionId: "a", scope: "current" }
    const message = { role: "assistant", seq: 1, text: "正文", reasoning: "思考" }
    const todos = [{ content: "检查", status: "in_progress" as const }]
    emit({ ...target, type: "snapshot", messages: [message], running: true, todos })
    const update = subscribe.mock.calls.find(([topic]) => topic === "chatUI")![2]
    const thought = find<HTMLDetailsElement>(".message details")
    thought.open = true
    expect(chat.panels.button.hidden).toBe(false)
    update({ reasoningDetails: true, activityStrip: true, todoPill: true, pluginCapsule: true })
    expect(find(".message").textContent).toContain("正文")
    expect(thought.hidden).toBe(true)
    expect(find(".todo-dock").hidden).toBe(true)
    expect(chat.panels.button.hidden).toBe(true)
    expect(find(".chat-status").textContent).toBe("")
    emit({ ...target, type: "draft", message: { ...message, seq: -1, reasoning: "流式" } })
    expect(find(".streaming details").hidden).toBe(true)
    update({})
    expect(thought.hidden).toBe(false)
    expect(thought.open).toBe(false)
    expect(find(".streaming details").textContent).toContain("流式")
    expect(find(".todo-dock").hidden).toBe(false)
    expect(chat.panels.button.hidden).toBe(false)
    expect(find(".chat-status").textContent).toBe("正在生成…")
  })

  it("仅当前轮更新速度，隐藏鲸尾或用量不影响阶段，切换会话清空计量", () => {
    chat.open("a")
    const target = { sessionId: "a", scope: "current" }
    const status = find(".chat-status")
    emit({ ...target, type: "snapshot", running: true, compacting: true })
    expect(status.textContent).toBe("正在压缩上下文…")
    emit({ ...target, type: "pulse", scope: "stale", pulse: { kind: "thinking", units: 450 } })
    emit({ ...target, type: "pulse", compacting: false })
    expect(status.textContent).toBe("正在运行…")
    emit({ ...target, type: "pulse", pulse: { kind: "tool", units: 150 } })
    expect(status.textContent).toBe("正在调用工具…≈30 tokens/秒")
    const update = subscribe.mock.calls.find(([topic]) => topic === "chatUI")![2]
    update({ whaleTail: true })
    expect(find(".run-tail").hidden).toBe(true)
    expect(status.textContent).toContain("tokens")
    update({ tokenCount: true })
    expect(find(".run-tail").hidden).toBe(false)
    expect(status.textContent).toBe("正在调用工具…")
    chat.open("b")
    emit({ sessionId: "b", scope: "next", type: "snapshot", running: true })
    expect(status.textContent).toBe("正在运行…")
    emit({ sessionId: "b", scope: "next", type: "status", running: false })
    expect(status.textContent).toBe("")
  })

  it("待办与用量和时间线共存，切换订阅后忽略旧清单", () => {
    chat.open("a")
    const target = { sessionId: "a", scope: "current" }
    const items = [{ content: "修改", status: "in_progress" as const }]
    emit({ ...target, type: "snapshot", running: true, todos: items })
    emit({ ...target, type: "usage", usage: { turns: 1 } })
    emit({ ...target, type: "timeline", timeline: { trees: [] } })
    const dock = find<HTMLDetailsElement>(".todo-dock")
    expect(dock.textContent).toContain("正在：修改")
    emit({ ...target, type: "todos", todos: [{ content: "已检查", status: "completed" }] })
    expect(dock.textContent).toContain("全部完成")
    expect(dock.textContent).not.toContain("修改")
    emit({ ...target, type: "todos", scope: "expired", todos: items })
    emit({ ...target, type: "status", scope: "expired", running: true })
    expect(dock.textContent).toContain("全部完成")
    emit({ ...target, type: "todos", todos: items })
    emit({ ...target, type: "status", running: false, todos: items })
    expect(dock.textContent).toContain("下一步：修改")
    expect(find(".timeline-dock").hidden).toBe(false)
    expect(find(".usage-trigger").hidden).toBe(false)
    dock.open = true
    emit({ ...target, type: "status", running: true })
    expect(dock.hidden).toBe(true)
    expect(dock.open).toBe(false)
    emit({ ...target, type: "todos", todos: items })
    emit({ ...target, type: "reset" })
    emit({ ...target, type: "todos", todos: items })
    expect(dock.hidden).toBe(true)
    emit({ ...target, type: "snapshot", todos: items })
    chat.open("b")
    emit({ ...target, type: "todos", todos: items })
    expect(dock.textContent).toBe("")
  })

  it.each(["切页", "快照", "断线", "切换会话"])(
    "%s 时取消历史及流式翻译，迟到结果不触发后续段落",
    async action => {
      translation.TranslationLimits.mockResolvedValue({
        provider: "bing",
        targetLanguage: "auto",
        maxTextChars: 4000,
      })
      const cancel = vi.fn()
      let complete!: (text: string) => void
      const pending = new Promise<string>(resolve => {
        complete = resolve
      })
      translation.TranslateReasoning.mockImplementation(() =>
        Object.assign(
          pending.then(text => text),
          { cancel },
        ),
      )
      chat.open("a")
      const message = { seq: 1, role: "assistant", text: "", reasoning: "First.\n\nSecond.\n\nTail" }
      emit({ type: "snapshot", sessionId: "a", scope: "s", messages: [message] })
      emit({ type: "draft", sessionId: "a", message: { ...message, seq: -1 } })
      for (const block of chat.root.querySelectorAll("details")) block.open = true
      await vi.waitFor(() => expect(chat.root.querySelectorAll(".translation button")).toHaveLength(2))
      for (const b of chat.root.querySelectorAll<HTMLButtonElement>(".translation button")) b.click()
      expect(translation.TranslateReasoning).toHaveBeenCalledTimes(2)
      if (action === "切页") {
        chat.root.hidden = true
        chat.leaveForeground()
        emit({
          type: "draft",
          sessionId: "a",
          message: { ...message, seq: -1, reasoning: message.reasoning + "\n\nMore." },
        })
        chat.root.hidden = false
      } else if (action === "切换会话") chat.open("b")
      else if (action === "快照") emit({ type: "snapshot", sessionId: "a", scope: "s2", messages: [message] })
      else emit({ type: "disconnected", sessionId: "a" })
      expect(cancel).toHaveBeenCalledTimes(2)
      complete("late")
      await new Promise(resolve => setTimeout(resolve, 0))
      expect(chat.root.textContent).not.toContain("late")
      expect(translation.TranslateReasoning).toHaveBeenCalledTimes(2)
    },
  )

  it("原主机重连后订阅原会话，保留各自的草稿且不重发", async () => {
    chat.open("a")
    type("第一条草稿")
    chat.open("b")
    type("第二条草稿")
    await vi.waitFor(() => expect(api.watch).toHaveBeenCalledWith("b", -1, "owner"))
    api.watch.mockClear()
    chat.resume()
    await vi.waitFor(() => expect(api.watch).toHaveBeenCalledExactlyOnceWith("b", -1, "owner"))
    expect(find<HTMLTextAreaElement>("textarea").value).toBe("第二条草稿")
    chat.open("a")
    expect(find<HTMLTextAreaElement>("textarea").value).toBe("第一条草稿")
    expect(api.send).not.toHaveBeenCalled()
  })

  it("历史补页按先后顺序排列，旧页不能串入新会话", async () => {
    chat.open("a")
    emit({
      type: "snapshot",
      sessionId: "a",
      beforeSeq: 8,
      hasMore: true,
      messages: [{ role: "user", text: "后", seq: 8 }],
    })
    api.history.mockResolvedValue({
      beforeSeq: 5,
      hasMore: true,
      messages: [{ role: "user", text: "前", seq: 5 }],
    })
    find(".older").click()
    await vi.waitFor(() => expect(chat.root.querySelectorAll("article")).toHaveLength(2))
    expect(api.history).toHaveBeenCalledWith("a", 8)
    expect(find("article").textContent).toBe("前")
    find(".older").click()
    chat.open("b")
    emit({ type: "snapshot", sessionId: "b" })
    emit({ type: "append", sessionId: "a", message: { role: "user", text: "迟到", seq: 9 } })
    await Promise.resolve()
    expect(api.history).toHaveBeenCalledWith("a", 5)
    expect(find(".history").childElementCount).toBe(0)
  })

  it("流式消息不重建历史或折叠已展开的思考，取消与落盘会清除草稿", () => {
    chat.open("a")
    emit({ type: "snapshot", sessionId: "a", messages: [{ role: "user", text: "问题", seq: 1 }] })
    const old = find("article")
    const stream = (text: string, reasoning: string) =>
      emit({
        sessionId: "a",
        type: "draft",
        message: { role: "assistant", text, reasoning, seq: -1 },
      })
    stream("", "思考")
    const details = find<HTMLDetailsElement>("details")
    details.open = true
    stream("**回答", "思考")
    expect(find(".streaming .markdown strong").textContent).toBe("回答")
    expect(find("details")).toBe(details)
    expect(details.open).toBe(true)
    expect(find("article")).toBe(old)
    stream("", "")
    expect(find(".streaming").childElementCount).toBe(0)
    stream("回答", "思考")
    emit({ type: "append", sessionId: "a", message: { role: "assistant", text: "**回答**", seq: 2 } })
    expect(find(".streaming").childElementCount).toBe(0)
    expect(find(".markdown strong").textContent).toBe("回答")
  })

  it("复用已完成的流式段落并保持滚动位置，收到改写时不保留旧段落", () => {
    chat.open("a")
    const scroll = find(".chat-scroll")
    Object.defineProperty(scroll, "scrollHeight", { value: 1000 })
    scroll.scrollTop = 100
    scroll.dispatchEvent(new Event("scroll"))
    const stream = (text: string) =>
      emit({ sessionId: "a", type: "draft", message: { role: "assistant", text, seq: -1 } })
    const prefix = "## 步骤\r\n\r\n" + "已完成。\r\n\r\n".repeat(50)
    stream(prefix + "**检查")
    const first = find(".streaming h2")
    expect(first.textContent).toBe("步骤")
    expect(find(".streaming .markdown strong").textContent).toBe("检查")
    stream(prefix + "**检查**\n\n- 读取\n- 写入")
    expect(find(".streaming h2")).toBe(first)
    expect(find(".streaming li").textContent).toBe("读取")
    expect(scroll.scrollTop).toBe(100)
    stream("[说明][link]\n\n")
    expect(first.isConnected).toBe(false)
    stream("[说明][link]\n\n[link]: https://example.org")
    expect(find(".streaming .link-text").textContent).toContain("说明")
    stream("|状态|\n|---|\n|完成|")
    expect(find(".streaming td").textContent).toBe("完成")
    expect(find(".streaming .link-text")).toBeNull()
  })

  it("代码围栏内不修复标记，不触发远程图片、链接、脚本或卡片", () => {
    chat.open("a")
    const stream = (text: string) =>
      emit({ sessionId: "a", type: "draft", message: { role: "assistant", text, seq: -1 } })
    const code = "~~~text\n**字面量\n\n`源码"
    stream(code)
    expect(find(".streaming code").textContent?.trim()).toBe("**字面量\n\n`源码")
    stream(
      code +
        "\n~~~\n\n![图片](https://example.org/img) [地址](javascript:alert(1))\n\n<img src=x onerror=alert(1)><script>secret=hidden</script>",
    )
    const body = find(".streaming .markdown")
    expect(body.textContent).toContain("图片")
    expect(body.textContent).toContain("地址")
    expect(body.innerHTML).not.toContain("hidden")
    expect(body.querySelector("a,img,script,iframe,[src],[href],[onerror],button")).toBeNull()
    for (const fence of ["~~~dsh-ui", "```dsh-app"]) {
      const source = "**说明**\n\n" + fence + "\n{"
      stream(source)
      expect(find(".streaming .message > .plain").textContent).toBe(source)
      expect(find(".streaming .markdown")).toBeNull()
    }
  })

  it("异常草稿、工具及子代理消息只显示遮罩后的源码，下一条正文仍能渲染", () => {
    chat.open("a")
    const text = "**说明** password=unpublished"
    const stream = (role: string) => emit({ sessionId: "a", type: "draft", message: { role, text, seq: -1 } })
    const parser = vi.spyOn(ui, "markdown").mockImplementationOnce(() => {
      throw new Error("invalid markdown")
    })
    try {
      stream("assistant")
      expect(find(".streaming .message > .plain").textContent).toBe("**说明** password=••••••")
      stream("assistant")
      expect(find(".streaming .markdown strong").textContent).toBe("说明")
      stream("tool")
      expect(find(".streaming .message > .plain").textContent).toBe("**说明** password=••••••")
      emit({ sessionId: "a", type: "snapshot", subagent: true })
      stream("assistant")
      expect(find(".streaming .message > .plain").textContent).toBe("**说明** password=••••••")
    } finally {
      parser.mockRestore()
    }
  })

  it("已提交消息与实时草稿均遮挡识别到的敏感字段", () => {
    chat.open("a")
    const text = "password=not-a-real-value"
    const message = { role: "user", text, seq: 1 }
    emit({ sessionId: "a", type: "snapshot", messages: [message] })
    emit({ sessionId: "a", type: "draft", message: { ...message, role: "assistant" } })
    expect(find(".history").textContent).toContain("password=••••••")
    expect(find(".streaming").textContent).toContain("password=••••••")
    expect(chat.root.innerHTML).not.toContain("not-a-real-value")
  })

  it("历史、命令日志和实时片段不显示门廊邀请", () => {
    chat.open("a")
    const text = "dshgo://go.dshtui.com/f#v1.example.pub.sign.last"
    emit({
      sessionId: "a",
      type: "snapshot",
      messages: [
        { role: "user", text, seq: 1 },
        { role: "assistant", text: "[邀请](" + text + ")", seq: 2 },
        { role: "command", text: "/foo " + text, commandId: "cmd", seq: 3 },
        { role: "command", text, commandId: "cmd", commandKind: "success", seq: 4 },
      ],
    })
    emit({ sessionId: "a", type: "draft", message: { role: "assistant", text: text.slice(0, -10), seq: -1 } })
    expect(find(".history").textContent).toContain("/f#••••••")
    expect(find(".command").textContent).toContain("/f#••••••")
    expect(find(".streaming").textContent).toContain("/f#••••••")
    expect(chat.root.innerHTML).not.toContain("v1.example")
  })

  it("审批按事件去重，主机发出 resolved 或重新订阅才移除", async () => {
    chat.open("a")
    const event: ChatEvent = { type: "approval", sessionId: "a", eventId: "1", toolName: "测试工具" }
    emit(event)
    emit(event)
    emit({ type: "snapshot", sessionId: "a" })
    expect(chat.root.querySelectorAll(".request-card")).toHaveLength(1)
    const allow = find(".request-card .primary")
    allow.click()
    allow.click()
    await Promise.resolve()
    expect(api.respond).toHaveBeenCalledExactlyOnceWith("1", "allowed-once", [])
    expect(allow.disabled).toBe(true)
    emit({ type: "resolved", sessionId: "a", eventId: "1" })
    expect(find(".request-card")).toBeNull()
    emit({ ...event, eventId: "2" })
    emit({ type: "reset", sessionId: "a" })
    expect(find(".request-card")).toBeNull()
  })

  it("单选切换时保留补充说明，多选保留多个标签", () => {
    chat.open("a")
    const options = [{ label: "甲" }, { label: "乙" }]
    emit({
      sessionId: "a",
      eventId: "q",
      type: "question",
      questions: [
        { id: "1", question: "单选", options },
        { id: "2", question: "多选", options, multiSelect: true },
      ],
    })
    find("input[type=radio]").click()
    find("fieldset .question-custom").click()
    const custom = find<HTMLInputElement>("fieldset input:not([type])")
    custom.value = "丙"
    custom.dispatchEvent(new Event("input"))
    chat.root.querySelectorAll<HTMLInputElement>("input[type=radio]")[1].click()
    expect(custom.value).toBe("丙")
    for (const box of chat.root.querySelectorAll<HTMLInputElement>("input[type=checkbox]")) box.click()
    find(".request-card .primary").click()
    expect(api.respond).toHaveBeenCalledWith("q", "answer", [
      { id: "1", selected: ["乙"], custom: "丙" },
      { id: "2", selected: ["甲", "乙"] },
    ])
  })
})

describe("消息发送", () => {
  it("第一次发送才创建会话，结果未知保留原请求 ID，改动内容重新分配", async () => {
    api.createNewChat.mockResolvedValue({ sessionId: "new" })
    api.sendWithFiles.mockRejectedValueOnce(new Error("unknown"))
    api.send.mockRejectedValue(new Error("unknown"))
    const input = type("你好")
    input.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", isComposing: true }))
    expect(api.createNewChat).not.toHaveBeenCalled()
    const send = find("button[type=submit]")
    send.click()
    send.click()
    await vi.waitFor(() => expect(send.disabled).toBe(false))
    const first = api.sendWithFiles.mock.calls[0][3]
    expect(first).toMatch(/^[\da-f-]{36}$/)
    expect(input.value).toBe("你好")
    send.click()
    await vi.waitFor(() => expect(send.disabled).toBe(false))
    expect(api.send.mock.calls[0][2]).toBe(first)
    type("你好！")
    api.send.mockResolvedValue(undefined)
    send.click()
    await vi.waitFor(() => expect(input.value).toBe(""))
    expect(api.createNewChat).toHaveBeenCalledTimes(1)
    expect(api.sendWithFiles).toHaveBeenCalledOnce()
    expect(api.send).toHaveBeenCalledTimes(2)
    expect(api.send.mock.calls[1][2]).not.toBe(first)
  })

  it("草稿仅在当前主机内按会话保留", () => {
    chat.open("a")
    const input = type("甲")
    chat.open("b")
    expect(input.value).toBe("")
    type("乙")
    chat.open("a")
    expect(input.value).toBe("甲")
    chat.reset()
    chat.open("a")
    expect(input.value).toBe("")
  })
})

describe("WebView 边界", () => {
  it("不允许 Markdown 生成导航、外网资源、表单或脚本", () => {
    const fragment = ui.markdown(
      [
        "[跳转](javascript:void(0)) ![图片](https://example.org/x)",
        "<img src=x onerror=alert(1)>",
        "<form><button>确认</button></form><script>throw 1</script>",
        "**安全内容**",
      ].join("\n\n"),
    )
    expect(fragment.querySelectorAll("a,img,form,button,script,[href],[src],[onerror]")).toHaveLength(0)
    expect(fragment.querySelector("strong")?.textContent).toBe("安全内容")
  })

  it("移动端仅显示可用的直连入口", () => {
    const page = connectPage({} as ToolContext, true)
    expect(page.querySelector(".connect-link input")).not.toBeNull()
    expect(page.querySelector(".connect-local, .manage")).toBeNull()
  })

  it("提交启动链接即清空输入，登录失败不回显原文", async () => {
    const connect = vi.fn().mockRejectedValue(new Error("dsh/invalid-login"))
    const page = connectPage({ connect } as unknown as ToolContext)
    document.body.append(page)
    const input = page.querySelector("input")!
    expect(input.type).toBe("password")
    input.value = "一次性测试输入"
    page.querySelector("form")!.requestSubmit()
    expect(connect).toHaveBeenCalledWith("一次性测试输入")
    expect(input.value).toBe("")
    await vi.waitFor(() => expect(page.textContent).toContain("dsh/invalid-login"))
    expect(page.innerHTML).not.toContain("一次性测试输入")
  })
})

const speech = vi.hoisted(() => vi.fn())
vi.mock("./tools/speechInput", () => ({ openSpeechInput: speech }))
it("inserts a transcript into the selected draft only and never sends it automatically", async () => {
  let insert: (text: string) => void
  const close = vi.fn()
  speech.mockImplementation(callback => {
    insert = callback
    return close
  })
  chat.open("a")
  const draft = type("keep replace end")
  draft.setSelectionRange(5, 12)
  find('button[aria-label="语音输入"]').click()
  await vi.waitFor(() => expect(speech).toHaveBeenCalledOnce())
  insert!("transcript")
  expect(draft.value).toBe("keep transcript end")
  chat.open("b")
  expect(close).toHaveBeenCalledOnce()
  insert!("late")
  expect(draft.value).toBe("")
  chat.open("a")
  expect(draft.value).toBe("keep transcript end")
  expect(api.send).not.toHaveBeenCalled()
})

it("keeps paged history and replaces only the overlapping suffix after a reconnect", async () => {
  const msg = (seq: number, text: string) => ({ seq, text, role: "user" })
  chat.open("a")
  emit({
    sessionId: "a",
    type: "snapshot",
    cursor: 10,
    beforeSeq: 8,
    hasMore: true,
    messages: [msg(8, "eight"), msg(10, "old")],
  })
  api.history.mockResolvedValue({ beforeSeq: 4, hasMore: true, messages: [msg(4, "four")] })
  find(".older").click()
  await vi.waitFor(() => expect(chat.root.querySelectorAll(".message")).toHaveLength(3))
  type("draft")
  chat.resume()
  await vi.waitFor(() => expect(api.watch).toHaveBeenLastCalledWith("a", 10, "owner"))
  expect(find(".history").inert).toBe(true)
  expect(find(".composer .primary").disabled).toBe(true)
  emit({
    sessionId: "a",
    type: "snapshot",
    cursor: 12,
    beforeSeq: 10,
    hasMore: true,
    messages: [msg(10, "ten"), msg(12, "twelve")],
  })
  expect(find(".composer .primary").disabled).toBe(false)
  expect(Array.from(chat.root.querySelectorAll(".message .plain"), el => el.textContent)).toEqual([
    "four",
    "eight",
    "ten",
    "twelve",
  ])
  expect(find<HTMLTextAreaElement>("textarea").value).toBe("draft")
  api.history.mockResolvedValue({ beforeSeq: 1, hasMore: false, messages: [msg(1, "one")] })
  find(".older").click()
  expect(api.history).toHaveBeenLastCalledWith("a", 4)
  await vi.waitFor(() => expect(find(".older")).toBeNull())
  emit({ sessionId: "a", type: "snapshot", cursor: 0, beforeSeq: 0, hasMore: false })
  expect(find(".message")).toBeNull()
})

it("appends an Android share after restoring the new-chat draft and keeps the current conversation intact", async () => {
  chat.open("active")
  type("existing chat")
  const setup = { model: "test-model" }
  api.loadDrafts.mockResolvedValue({ scope: "owner", texts: [{ id: "", text: "saved  ", setup }] })
  chat.bindDrafts(true)
  expect(await chat.appendSharedText("/example\nhttps://example.invalid/", () => true)).toBe("")
  expect(find<HTMLTextAreaElement>("textarea").value).toBe("existing chat")
  chat.open("")
  expect(find<HTMLTextAreaElement>("textarea").value).toBe("saved  \n\n/example\nhttps://example.invalid/")
  await chat.flushDrafts()
  expect(api.saveDrafts.mock.calls).toEqual([
    ["owner", [{ id: "", text: "saved  \n\n/example\nhttps://example.invalid/", setup }]],
  ])
  expect(api.send).not.toHaveBeenCalled()
  expect(api.createNewChat).not.toHaveBeenCalled()
})

it("refuses a share when the host changes, the dialog closes or saved drafts cannot be read", async () => {
  api.loadDrafts.mockResolvedValue({ scope: "owner", texts: [] })
  chat.bindDrafts(true)
  const stale = chat.appendSharedText("first", () => true)
  chat.bindDrafts(true)
  expect(await stale).not.toBe("")
  let open = true
  const cancelled = chat.appendSharedText("second", () => open)
  open = false
  expect(await cancelled).not.toBe("")
  document.body.append(Object.assign(document.createElement("div"), { id: "notice" }))
  api.loadDrafts.mockRejectedValue(new Error())
  chat.bindDrafts(true)
  expect(await chat.appendSharedText("third", () => true)).not.toBe("")
  await chat.flushDrafts()
  expect(find<HTMLTextAreaElement>("textarea").value).toBe("")
  expect(api.saveDrafts).not.toHaveBeenCalled()
  expect(api.send).not.toHaveBeenCalled()
  expect(api.createNewChat).not.toHaveBeenCalled()
})

it("adds a shared file locally, then removes it without changing the restored text or setup", async () => {
  const setup = { model: "draft-model" }
  api.loadDrafts.mockResolvedValue({ scope: "host", texts: [{ id: "", text: "existing text", setup }] })
  chat.bindDrafts(true)
  const file = new File(["shared body"], "example.txt")
  expect(await chat.appendSharedText("", () => true, [], [file])).toBe("")
  expect(find(".file-preview").textContent).toContain("example.txt")
  expect(find<HTMLTextAreaElement>("textarea").value).toBe("existing text")
  find(".file-preview button").click()
  expect(find(".file-preview")).toBeNull()
  expect(find<HTMLTextAreaElement>("textarea").value).toBe("existing text")
  await chat.flushDrafts()
  for (const [, edits] of api.saveDrafts.mock.calls)
    expect(edits).toEqual([{ id: "", text: "existing text", setup }])
  expect(api.createNewChat).not.toHaveBeenCalled()
  expect(api.send).not.toHaveBeenCalled()
})

it("未答完的提问卡仅在同一主机和同一次请求返回时恢复，完成后清除", () => {
  const event: ChatEvent = {
    sessionId: "a",
    eventId: "pending",
    type: "question",
    questions: [{ id: "db", question: "数据库", options: [{ label: "PostgreSQL" }, { label: "SQLite" }] }],
  }
  const input = () => find<HTMLInputElement>("fieldset input:not([type])")
  const first = () => find<HTMLInputElement>("fieldset input[type=radio]")
  function edit() {
    first().click()
    find(".question-custom").click()
    input().value = "  保留旧数据  "
    input().dispatchEvent(new Event("input"))
  }

  chat.open("a")
  emit(event)
  edit()
  chat.open("b")
  chat.open("a")
  emit(event)
  emit({ type: "snapshot", sessionId: "a" })
  expect(input().hidden).toBe(false)
  expect(input().value).toBe("  保留旧数据  ")
  expect(first().checked).toBe(true)
  find(".request-card .primary").click()
  expect(api.respond).toHaveBeenCalledExactlyOnceWith("pending", "answer", [
    { id: "db", selected: ["PostgreSQL"], custom: "保留旧数据" },
  ])
  emit({ type: "resolved", sessionId: "a", eventId: "pending" })
  emit(event)
  expect(input().value).toBe("")
  expect(first().checked).toBe(false)

  edit()
  chat.reset()
  chat.open("a")
  emit(event)
  expect(input().value).toBe("")
  expect(first().checked).toBe(false)
  edit()
  chat.open("b")
  chat.open("a")
  emit({ type: "snapshot", sessionId: "a" })
  emit(event)
  expect(input().value).toBe("")
  expect(first().checked).toBe(false)
})
