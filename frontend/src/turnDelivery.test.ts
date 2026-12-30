// @vitest-environment jsdom
import { beforeEach, expect, it, vi } from "vitest"
import type { ChatEvent } from "./api"
import { Chat } from "./chat"
import { applyLanguage } from "./i18n"

const api = vi.hoisted(() => ({
  watch: vi.fn(),
  onChat: vi.fn(),
  inbox: vi.fn(async () => ({ items: [] })),
  send: vi.fn(),
  sendWithFiles: vi.fn(),
  sendDuringTurn: vi.fn(),
  respond: vi.fn(),
  commands: vi.fn(async () => []),
  loadDrafts: vi.fn(async () => ({ scope: "host", texts: [] })),
  saveDrafts: vi.fn(),
  saveLastSession: vi.fn(),
  cancel: vi.fn(),
  promptConnection: vi.fn(async () => "connection"),
  stagePromptFile: vi.fn(),
  discardPromptFile: vi.fn(),
}))
vi.mock("./api", () => ({ api, subscribe: () => vi.fn(), rpc: async () => null }))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({}))

let chat: Chat
let emit: (event: ChatEvent) => void
let input: HTMLTextAreaElement
const fallback = "没能停下本轮，已作为插话发送"
const submit = () => input.form!.requestSubmit()
const sendButton = () => input.form!.querySelector<HTMLButtonElement>("[type=submit]")!
const cardButton = () => chat.root.querySelector<HTMLButtonElement>(".request-card .primary")!
const appCommand = vi.fn()

function mode() {
  const select = chat.root.querySelector<HTMLSelectElement>("select.send-mode")
  return select?.closest("[hidden]") ? null : select
}

function snapshot(sessionId = "a", scope = "first", running = true) {
  emit({ type: "snapshot", sessionId, scope, running, messages: [] })
}

function ask(eventId = "one", questions = [{ id: "choice", question: "继续？" }]) {
  emit({ type: "question", sessionId: "a", eventId, questions })
}

function type(text: string) {
  input.value = text
  input.dispatchEvent(new Event("input"))
}

function choose(value: string) {
  const select = mode()!
  expect(select).toBeTruthy()
  select.value = value
  select.dispatchEvent(new Event("change"))
}

function pending(mock: typeof api.sendDuringTurn) {
  let resolve!: (result: string) => void
  mock.mockReturnValueOnce(new Promise<string>(done => (resolve = done)))
  return async (result: string) => {
    resolve(result)
    await new Promise(done => setTimeout(done, 0))
  }
}

async function attach() {
  const picker = input.form!.querySelector<HTMLInputElement>("input[type=file]")!
  const image = new File([new Uint8Array([137, 80, 78, 71, 13, 10, 26, 10])], "cover.png")
  Object.defineProperty(picker, "files", { value: [image, new File(["brief"], "brief.txt")] })
  picker.dispatchEvent(new Event("change"))
  await vi.waitFor(() => expect(input.form!.textContent).toContain("brief.txt"))
  expect(api.stagePromptFile).not.toHaveBeenCalled()
}

beforeEach(() => {
  vi.resetAllMocks()
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
    },
  )
  api.onChat.mockImplementation(fn => {
    emit = fn
  })
  chat = new Chat(vi.fn(), vi.fn(), vi.fn(), appCommand)
  chat.bindConnection(Promise.resolve("owner"))
  const notice = document.createElement("div")
  notice.id = "notice"
  document.body.replaceChildren(notice, chat.root)
  chat.open("a")
  input = chat.root.querySelector("textarea")!
})

it.each([true, false])("唯一问题由输入框直接回答，等待确认时与卡片互斥，运行中 %s", async running => {
  snapshot("a", "first", running)
  ask()
  expect(input.placeholder).toBe("输入回答…")
  expect(chat.root.querySelector(".turn-delivery")?.textContent).toContain("发送文字将回答待答问题")
  if (running) expect(mode()?.value).toBe("answer")
  type("  继续  ")
  const finish = pending(api.respond)
  submit()
  submit()
  for (const button of chat.root.querySelectorAll<HTMLButtonElement>(".request-card button")) {
    expect(button.disabled).toBe(true)
    button.click()
  }
  expect(api.respond).toHaveBeenCalledExactlyOnceWith("one", "answer", [
    { id: "choice", selected: [], custom: "继续" },
  ])
  expect(input.value).toBe("  继续  ")
  emit({ type: "resolved", sessionId: "a", eventId: "one" })
  await finish("")
  expect(chat.hasDrafts).toBe(false)
  expect(input.value).toBe("")
  expect(input.placeholder).toBe("给 DSH 发送消息…")
  expect(api.send).not.toHaveBeenCalled()
  expect(api.sendDuringTurn).not.toHaveBeenCalled()
})

it("卡片先提交锁定直接回答，失败可改用主输入框，失效后不降级为插话", async () => {
  snapshot()
  ask()
  const custom = chat.root.querySelector<HTMLInputElement>(".request-card fieldset input")!
  custom.value = "卡片回答"
  custom.dispatchEvent(new Event("input"))
  type("输入框回答")
  api.respond.mockRejectedValueOnce(new Error("retry")).mockRejectedValueOnce(new Error("dsh/request-not-pending"))
  cardButton().click()
  expect(sendButton().disabled).toBe(true)
  submit()
  expect(api.respond).toHaveBeenCalledOnce()
  await vi.waitFor(() => expect(sendButton().disabled).toBe(false))
  submit()
  await vi.waitFor(() => expect(input.readOnly).toBe(false))
  expect(input.value).toBe("输入框回答")
  expect(custom.value).toBe("卡片回答")
  expect(input.form!.parentElement!.textContent).toContain("请求已失效")
  expect(sendButton().disabled).toBe(true)
  expect(cardButton().disabled).toBe(true)
  submit()
  expect(api.respond).toHaveBeenCalledTimes(2)
  expect(api.sendDuringTurn).not.toHaveBeenCalled()
  expect(api.send).not.toHaveBeenCalled()
})

it.each(["steer", "queue", "interrupt"])("单题时可以主动选择 %s，下次默认回答", async choice => {
  snapshot()
  ask()
  choose(choice)
  type("发送普通消息")
  emit({ type: "status", sessionId: "a", running: true })
  expect(input.placeholder).toBe("给 DSH 发送消息…")
  submit()
  await vi.waitFor(() => expect(input.value).toBe(""))
  expect(api.sendDuringTurn).toHaveBeenCalledExactlyOnceWith(
    "a",
    "first",
    choice,
    "发送普通消息",
    expect.any(String),
    [],
    [],
  )
  expect(api.respond).not.toHaveBeenCalled()
  expect(mode()?.value).toBe("answer")
})

it.each(["另一个请求", "多题", "审批"])("有%s时发送消息，恢复唯一单题后重新显示直答", async extra => {
  snapshot()
  if (extra !== "多题") ask()
  if (extra === "审批") emit({ type: "approval", eventId: "two", sessionId: "a", toolName: "read" })
  else if (extra === "多题")
    ask("two", [
      { id: "q1", question: "一" },
      { id: "q2", question: "二" },
    ])
  else ask("two")
  expect(mode()?.value).toBe("steer")
  type("另发消息")
  submit()
  await vi.waitFor(() => expect(input.value).toBe(""))
  expect(api.sendDuringTurn).toHaveBeenCalledOnce()
  expect(api.respond).not.toHaveBeenCalled()
  type("保留文字")
  emit({ type: "resolved", eventId: "two", sessionId: "a" })
  ask()
  expect(mode()?.value).toBe("answer")
  expect(input.value).toBe("保留文字")
})

it("引用和附件仍投递消息，移除后恢复直接回答", async () => {
  emit({
    type: "snapshot",
    sessionId: "a",
    scope: "first",
    running: true,
    messages: [{ role: "user", seq: 1, text: "原文" }],
  })
  ask()
  chat.root.querySelector<HTMLButtonElement>(".quote-message")!.click()
  expect(mode()?.value).toBe("steer")
  type("问一下")
  submit()
  await vi.waitFor(() => expect(input.value).toBe(""))
  expect(api.sendDuringTurn.mock.calls[0][3]).toBe("> 原文\n\n问一下")
  expect(mode()?.value).toBe("answer")
  await attach()
  expect(mode()?.value).toBe("steer")
  input.form!.querySelector<HTMLButtonElement>(".file-preview button")!.click()
  expect(mode()?.value).toBe("steer")
  input.form!.querySelector<HTMLButtonElement>(".previews button")!.click()
  expect(mode()?.value).toBe("answer")
  expect(api.respond).not.toHaveBeenCalled()
})

it("命令优先，等待目录期间换题不把原稿投给新问题或消息", async () => {
  snapshot()
  ask()
  type("/model")
  submit()
  await vi.waitFor(() => expect(input.value).toBe(""))
  expect(appCommand).toHaveBeenCalledWith("model")
  emit({ type: "commands", sessionId: "a" })
  let finish!: () => void
  api.commands.mockReturnValueOnce(new Promise(done => (finish = () => done([]))))
  type("/unknown path")
  submit()
  emit({ type: "resolved", sessionId: "a", eventId: "one" })
  ask("replacement")
  finish()
  await new Promise(done => setTimeout(done, 0))
  expect(input.value).toBe("/unknown path")
  expect(api.respond).not.toHaveBeenCalled()
  expect(api.sendDuringTurn).not.toHaveBeenCalled()
  submit()
  await vi.waitFor(() => expect(input.value).toBe(""))
  expect(api.respond).toHaveBeenCalledExactlyOnceWith("replacement", "answer", [
    { id: "choice", selected: [], custom: "/unknown path" },
  ])
})

it("迟到的拒绝只保留原会话回答，重试成功才清除存储的草稿", async () => {
  chat.bindDrafts(true)
  snapshot()
  ask()
  type("原回答")
  await chat.flushDrafts()
  let reject!: (reason: Error) => void
  api.respond.mockReturnValueOnce(new Promise((_, fail) => (reject = fail)))
  submit()
  chat.open("b")
  snapshot("b", "second")
  type("新草稿")
  reject(new Error("retry"))
  await new Promise(done => setTimeout(done, 0))
  expect(input.value).toBe("新草稿")
  expect(chat.root.textContent).not.toContain("retry")
  expect(api.saveDrafts).toHaveBeenCalledExactlyOnceWith("host", [{ id: "a", text: "原回答" }])
  chat.open("a")
  snapshot("a", "third")
  ask()
  expect(input.value).toBe("原回答")
  submit()
  await vi.waitFor(() => expect(input.value).toBe(""))
  await chat.flushDrafts()
  expect(api.saveDrafts).toHaveBeenLastCalledWith("host", [
    { id: "b", text: "新草稿" },
    { id: "a", text: "" },
  ])
})

it("切换语言保留直答状态，重订阅后旧卡片不接收输入", async () => {
  snapshot()
  ask()
  type("保留")
  try {
    await applyLanguage("en")
    chat.relabel()
    expect(input.placeholder).toBe("Type your answer…")
    expect(sendButton().title).toBe("Answer question")
    expect(input.value).toBe("保留")
    emit({ type: "reset", sessionId: "a" })
    submit()
    expect(api.respond).not.toHaveBeenCalled()
    snapshot("a", "second")
    expect(mode()?.value).toBe("steer")
    expect(input.value).toBe("保留")
  } finally {
    await applyLanguage("zh")
  }
})

it("旧主机迟到的成功回执不清除新主机同名会话的草稿或待答请求", async () => {
  snapshot()
  ask()
  const finish = pending(api.respond)
  type("旧回答")
  submit()
  chat.reset()
  chat.open("a")
  snapshot("a", "second")
  ask("new")
  type("新回答")
  const custom = chat.root.querySelector<HTMLInputElement>(".request-card fieldset input")!
  custom.value = "新卡片回答"
  custom.dispatchEvent(new Event("input"))
  await finish("")
  expect(custom.value).toBe("新卡片回答")
  expect(input.value).toBe("新回答")
  expect(mode()?.value).toBe("answer")
  expect(sendButton().disabled).toBe(false)
  expect(cardButton().disabled).toBe(false)
  expect(api.respond).toHaveBeenCalledOnce()
})

it("消息结果未确认时，新问题不劫持原请求的重试", async () => {
  snapshot()
  type("原消息")
  api.sendDuringTurn.mockRejectedValueOnce(new Error("lost"))
  submit()
  await vi.waitFor(() => expect(input.readOnly).toBe(false))
  ask()
  expect(mode()?.value).toBe("steer")
  submit()
  await vi.waitFor(() => expect(input.value).toBe(""))
  expect(api.sendDuringTurn).toHaveBeenCalledTimes(2)
  expect(api.sendDuringTurn.mock.calls[1]).toEqual(api.sendDuringTurn.mock.calls[0])
  expect(api.respond).not.toHaveBeenCalled()
  expect(mode()?.value).toBe("answer")
})

it.each([
  ["steer", "steer"],
  ["queue", "queue"],
  ["interrupt", "queue"],
  ["interrupt", "steer"],
])("运行中选择 %s，按主机实际投递方式 %s 提示", async (requested, actual) => {
  snapshot()
  expect(mode()?.value).toBe("steer")
  expect(Array.from(mode()!.options, option => option.value).sort()).toEqual(["interrupt", "queue", "steer"])
  if (requested !== "steer") choose(requested)
  type("补充")
  api.sendDuringTurn.mockResolvedValueOnce(actual)
  submit()
  submit()
  await vi.waitFor(() => expect(input.value).toBe(""))
  expect(api.sendDuringTurn).toHaveBeenCalledExactlyOnceWith(
    "a",
    "first",
    requested,
    "补充",
    expect.stringMatching(/^[\da-f-]{36}$/),
    [],
    [],
  )
  expect(api.send).not.toHaveBeenCalled()
  expect(api.cancel).not.toHaveBeenCalled()
  expect(document.body.textContent!.includes(fallback)).toBe(requested === "interrupt" && actual === "steer")
})

it("同一轮中断消息失败可按原请求重试，成功后下一条恢复插话", async () => {
  snapshot()
  choose("interrupt")
  type("先处理这条")
  api.sendDuringTurn.mockRejectedValueOnce(new Error("lost")).mockResolvedValueOnce("queue")
  submit()
  await vi.waitFor(() => expect(chat.root.querySelector(".problem")?.textContent).toBeTruthy())
  expect(input.value).toBe("先处理这条")
  expect(mode()?.value).toBe("interrupt")
  expect(api.sendDuringTurn).toHaveBeenCalledOnce()
  const first = api.sendDuringTurn.mock.calls[0]
  expect(first[2]).toBe("interrupt")
  submit()
  await vi.waitFor(() => expect(input.value).toBe(""))
  expect(api.sendDuringTurn.mock.calls).toEqual([first, first])
  expect(mode()?.value).toBe("steer")
  api.sendDuringTurn.mockResolvedValueOnce("steer")
  type("再补充")
  submit()
  await vi.waitFor(() => expect(input.value).toBe(""))
  expect(api.sendDuringTurn).toHaveBeenLastCalledWith("a", "first", "steer", "再补充", expect.any(String), [], [])
  expect(api.sendDuringTurn.mock.calls[2][4]).not.toBe(first[4])
})

it("附件回执就绪后才投递，未获确认时保留原请求与附件供手动重试", async () => {
  snapshot()
  choose("queue")
  type("请检查")
  await attach()
  const complete = pending(api.stagePromptFile)
  api.sendDuringTurn.mockRejectedValueOnce(new Error("lost")).mockResolvedValueOnce("queue")
  submit()
  await vi.waitFor(() => expect(api.stagePromptFile).toHaveBeenCalledOnce())
  expect(api.sendDuringTurn).not.toHaveBeenCalled()
  await complete("receipt")
  await vi.waitFor(() => expect(chat.root.querySelector(".problem")?.textContent).toBeTruthy())
  expect(input.value).toBe("请检查")
  expect(input.form!.textContent).toContain("brief.txt")
  expect(api.sendDuringTurn).toHaveBeenCalledExactlyOnceWith(
    "a",
    "first",
    "queue",
    "请检查",
    expect.any(String),
    [{ name: "cover.png", mediaType: "image/png", data: "iVBORw0KGgo=" }],
    ["receipt"],
  )
  const first = api.sendDuringTurn.mock.calls[0]
  expect(api.stagePromptFile).toHaveBeenCalledExactlyOnceWith(
    "connection",
    "a",
    expect.objectContaining({ name: "brief.txt", upload: first[4] + "-0" }),
  )
  submit()
  await vi.waitFor(() => expect(chat.hasDrafts).toBe(false))
  expect(api.sendDuringTurn.mock.calls).toEqual([first, first])
  expect(api.stagePromptFile).toHaveBeenCalledOnce()
  expect(api.sendWithFiles).not.toHaveBeenCalled()
  expect(api.send).not.toHaveBeenCalled()
})

it("回到空闲时按普通消息发送，下一轮恢复默认插话", async () => {
  snapshot()
  choose("interrupt")
  emit({ type: "status", sessionId: "a", running: false })
  expect(mode()).toBeNull()
  type("下一题")
  submit()
  await vi.waitFor(() => expect(input.value).toBe(""))
  expect(api.send).toHaveBeenCalledExactlyOnceWith("a", "下一题", expect.any(String), [])
  expect(api.sendDuringTurn).not.toHaveBeenCalled()
  emit({ type: "status", sessionId: "a", running: true })
  expect(mode()?.value).toBe("steer")
})

it.each(["切换会话", "重置主机", "重置订阅"])("%s 后不沿用旧模式或显示迟到的中断结果", async change => {
  snapshot()
  choose("interrupt")
  const complete = pending(api.sendDuringTurn)
  type("旧请求")
  submit()
  await vi.waitFor(() => expect(api.sendDuringTurn).toHaveBeenCalledOnce())
  const id = change === "切换会话" ? "b" : "a"
  if (change === "重置主机") chat.reset()
  if (change === "重置订阅") emit({ type: "reset", sessionId: "a" })
  chat.open(id)
  snapshot(id, "second")
  expect(mode()?.value).toBe("steer")
  if (change !== "重置订阅") type("新草稿")
  await complete("steer")
  expect(document.body.textContent).not.toContain(fallback)
  if (change !== "重置订阅") expect(input.value).toBe("新草稿")
  expect(api.sendDuringTurn).toHaveBeenCalledOnce()
})

it("暂存未结束时切换会话，旧回执不能触发投递", async () => {
  snapshot()
  choose("interrupt")
  await attach()
  const complete = pending(api.stagePromptFile)
  submit()
  await vi.waitFor(() => expect(api.stagePromptFile).toHaveBeenCalledOnce())
  chat.open("b")
  snapshot("b", "second")
  type("新草稿")
  await complete("old-receipt")
  expect(input.value).toBe("新草稿")
  expect(api.sendDuringTurn).not.toHaveBeenCalled()
  expect(api.sendWithFiles).not.toHaveBeenCalled()
  expect(api.send).not.toHaveBeenCalled()
})

it("显式审批题不提供输入框直答，键入选项只作为普通消息发送", async () => {
  snapshot()
  emit({
    type: "question",
    sessionId: "a",
    eventId: "cost",
    questions: [
      {
        id: "media",
        intent: { kind: "approval" },
        question: "确认本次费用？",
        detail: "仅适用于本次操作",
        options: [{ label: "同意" }, { label: "拒绝" }],
      },
    ],
  })
  expect(chat.root.querySelector(".request-card .question-custom")).toBeNull()
  expect(mode()?.querySelector("option[value=answer]")).toBeNull()
  expect(mode()?.value).toBe("steer")
  type("同意")
  submit()
  await vi.waitFor(() => expect(api.sendDuringTurn).toHaveBeenCalledOnce())
  expect(api.respond).not.toHaveBeenCalled()
  expect(cardButton().disabled).toBe(true)
  chat.root.querySelector<HTMLInputElement>(".request-card [type=radio]")!.click()
  expect(api.respond).not.toHaveBeenCalled()
  cardButton().click()
  expect(api.respond).toHaveBeenCalledExactlyOnceWith("cost", "answer", [{ id: "media", selected: ["同意"] }])
})
