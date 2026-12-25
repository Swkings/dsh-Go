// @vitest-environment jsdom
import { beforeEach, expect, it, vi } from "vitest"
import type { ChatEvent } from "./api"
import { Chat } from "./chat"

const api = vi.hoisted(() => ({
  watch: vi.fn(),
  onChat: vi.fn(),
  inbox: vi.fn(async () => ({ items: [] })),
  send: vi.fn(),
  sendWithFiles: vi.fn(),
  sendDuringTurn: vi.fn(),
  cancel: vi.fn(),
  promptConnection: vi.fn(async () => "connection"),
  stagePromptFile: vi.fn(),
  discardPromptFile: vi.fn(),
}))
vi.mock("./api", () => ({ api }))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({}))

let chat: Chat
let emit: (event: ChatEvent) => void
let input: HTMLTextAreaElement
const fallback = "没能停下本轮，已作为插话发送"
const submit = () => input.form!.requestSubmit()

function mode() {
  const select = chat.root.querySelector<HTMLSelectElement>("select.send-mode")
  return select?.closest("[hidden]") ? null : select
}

function snapshot(sessionId = "a", scope = "first", running = true) {
  emit({ type: "snapshot", sessionId, scope, running, messages: [] })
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
  chat = new Chat(vi.fn(), vi.fn(), vi.fn())
  const notice = document.createElement("div")
  notice.id = "notice"
  document.body.replaceChildren(notice, chat.root)
  chat.open("a")
  input = chat.root.querySelector("textarea")!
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
