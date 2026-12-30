// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import whale from "../../app/assets/pets/deepy-whale/pack.json"
import girl from "../../app/assets/pets/whale-girl/pack.json"
import pink from "../../app/assets/pets/pink-fish/pack.json"
import type { ChatEvent } from "./api"
import { Chat } from "./chat"
import { setPet } from "./tools/workshopPet"
import type { Entry } from "./tools/workshopModel"

const api = vi.hoisted(() => ({
  watch: vi.fn(),
  onChat: vi.fn(),
  inbox: vi.fn(async () => ({ items: [] })),
}))
vi.mock("./api", () => ({ api, subscribe: () => vi.fn(), rpc: async () => null }))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({}))

let chat: Chat
let emit: (event: ChatEvent) => void
const send = (type: ChatEvent["type"], fields: Partial<ChatEvent> = {}) =>
  emit({ sessionId: "a", type, ...fields })
const wait = (ms: number) => vi.advanceTimersByTimeAsync(ms)
const sheet = () => document.querySelector<HTMLImageElement>(".ws-friend img")!.dataset.sheet

function mount(pack: typeof whale | typeof girl | typeof pink, states: Record<string, string[]> = pack.states) {
  const assets = Object.fromEntries(
    Object.values(pack.animations).map(a => [a.sheet, "data:image/png;base64,aGVsbG8="]),
  )
  setPet({ entry: { title: { zh: pack.name } } as Entry, manifest: { ...pack, states }, assets }, vi.fn())
}

beforeEach(() => {
  vi.useFakeTimers()
  vi.stubGlobal("matchMedia", () => Object.assign(new EventTarget(), { matches: false }))
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
      disconnect() {}
    },
  )
  api.onChat.mockImplementation(callback => (emit = callback))
  chat = new Chat(vi.fn(), vi.fn(), vi.fn())
  chat.bindConnection(Promise.resolve("owner"))
  document.body.replaceChildren(chat.root)
  chat.open("a")
  send("snapshot", { scope: "scope", messages: [] })
})

afterEach(() => {
  setPet(undefined, vi.fn())
  document.body.replaceChildren()
  vi.useRealTimers()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

it.each([
  [whale, 5200, 4800],
  [girl, 3040, 1480],
  [pink, 5200, 4800],
] as const)("$0.id 从模型等待到回复、审批与提问，再按素材时长完成或失败", async (pack, happy, error) => {
  vi.spyOn(Math, "random").mockReturnValue(0.5)
  mount(pack)
  const fish = pack === pink
  const draft = { seq: -1, role: "assistant", reasoning: "推理", text: "" }
  send("status", { running: true })
  send("draft", { message: draft })
  expect(sheet()).toBe(fish ? "think-in.png" : "thinking.png")
  await wait(500)
  expect(sheet()).toBe(fish ? "think.png" : "thinking.png")
  send("draft", { message: { ...draft, text: "正在输出" } })
  await wait(300)
  send("draft", { message: { ...draft, text: "正在输出正文" } })
  await wait(300)
  expect(sheet()).toBe(fish ? "type.png" : "typing.png")
  send("approval", { eventId: "1" })
  send("question", { eventId: "2" })
  await wait(10000)
  send("resolved", { eventId: "1" })
  expect(sheet()).toBe(fish ? "wave.png" : "notification.png")
  send("resolved", { eventId: "2" })
  await wait(600)
  expect(sheet()).toBe(fish ? "type.png" : "typing.png")
  send("status", { turnEnd: "done" })
  await wait(1499)
  expect(sheet()).toBe("idle.png")
  await wait(1)
  expect(sheet()).toBe("happy.png")
  await wait(happy)
  expect(sheet()).toBe("idle.png")
  send("status", { running: true })
  send("status", { running: false })
  send("status", { turnEnd: "failed" })
  expect(sheet()).toBe(fish ? "cry-in.png" : "error.png")
  await wait(error - 1)
  expect(sheet()).toBe(fish ? "cry.png" : "error.png")
  await wait(1)
  expect(sheet()).toBe("idle.png")
})

it("接续回合取消庆祝，快照与停止不触发完成，工具结束和重试等待最短展示时间", async () => {
  send("snapshot", { scope: "scope", running: true, toolActive: true })
  mount(whale)
  expect(sheet()).toBe("typing.png")
  send("activity")
  await wait(999)
  expect(sheet()).toBe("typing.png")
  await wait(1)
  expect(sheet()).toBe("thinking.png")
  send("append", { message: { role: "tool", seq: 1, text: "read", toolStart: true }, toolActive: true })
  expect(sheet()).toBe("typing.png")
  send("status", { turnEnd: "done" })
  await wait(600)
  send("status", { running: true })
  await wait(3000)
  expect(sheet()).toBe("thinking.png")
  send("status", { turnEnd: "stopped" })
  await wait(2000)
  expect(sheet()).toBe("idle.png")
})

it("失败优先于未决请求，切换会话和断线清除旧计时，忽略其他会话", async () => {
  mount(whale)
  send("question", { eventId: "q" })
  send("status", { turnEnd: "failed" })
  expect(sheet()).toBe("error.png")
  await wait(4800)
  expect(sheet()).toBe("notification.png")
  send("disconnected")
  expect(sheet()).toBe("idle.png")
  send("snapshot", { scope: "new", running: true })
  send("status", { turnEnd: "done" })
  chat.open("b")
  send("status", { turnEnd: "failed" })
  await wait(2000)
  expect(sheet()).toBe("idle.png")
})

it("缺少状态动画沿用待机，替换素材后仅恢复当前状态", async () => {
  mount(whale, { idle: ["idle"] })
  send("status", { running: true })
  expect(sheet()).toBe("idle.png")
  mount(girl)
  expect(sheet()).toBe("thinking.png")
  send("status", { turnEnd: "done" })
  mount(whale)
  await wait(2000)
  expect(sheet()).toBe("idle.png")
})
