// @vitest-environment jsdom
import { beforeEach, expect, it, vi } from "vitest"
import type { ChatEvent, SessionUsage } from "./api"
import { Chat } from "./chat"
import { formatTokens } from "./usage"

const api = vi.hoisted(() => ({
  watch: vi.fn(),
  unwatch: vi.fn(),
  inbox: vi.fn(async () => ({ items: [] })),
  onChat: vi.fn(),
  send: vi.fn(),
}))
vi.mock("./api", () => ({ api, subscribe: () => vi.fn(), rpc: async () => null }))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({}))

let emit: (event: ChatEvent) => void
let chat: Chat
let trigger: HTMLButtonElement
function snapshot(scope = "s") {
  emit({ type: "snapshot", sessionId: "a", scope, messages: [] })
}
function usage(usage?: SessionUsage, scope = "s", sessionId = "a") {
  emit({ type: "usage", sessionId, scope, usage })
}
function dialog() {
  return document.querySelector<HTMLDialogElement>(".usage-dialog[open]")
}
function rows() {
  return Object.fromEntries(
    [...dialog()!.querySelectorAll("dt")].map(dt => [dt.textContent, dt.nextElementSibling!.textContent]),
  )
}
beforeEach(() => {
  vi.clearAllMocks()
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
    },
  )
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
  api.onChat.mockImplementation(fn => (emit = fn))
  chat = new Chat(vi.fn(), vi.fn(), vi.fn())
  chat.bindConnection(Promise.resolve("owner"))
  document.body.replaceChildren(chat.root)
  chat.open("a")
  trigger = chat.root.querySelector(".compose-bar .usage-trigger")!
})

it("展开真实主机投影时区分预计与实测，保留零值且不发送草稿", () => {
  snapshot()
  expect(trigger.hidden).toBe(true)
  // Same projection as TestUsageCapturedReply in internal/dsh.
  usage({
    uncachedInput: 10129,
    output: 2,
    cacheRead: 0,
    cacheWrite: 0,
    pressureTokens: 10129,
    projectedTokens: 10142,
    contextWindow: 1000000,
    systemTokens: 1467,
    toolsTokens: 5157,
    messageTokens: 2038,
    turns: 1,
    llmMs: 1314,
    toolMs: 0,
  })
  expect(trigger.hidden).toBe(false)
  expect(trigger.type).toBe("button")
  expect(trigger.textContent).toBe("≈1%")
  expect(trigger.getAttribute("aria-label")).toContain("预计下次请求 ≈1%")
  const input = chat.root.querySelector("textarea")!
  input.value = "保留这条消息"
  input.dispatchEvent(new Event("input"))
  trigger.click()
  expect(dialog()!.getAttribute("aria-label")).toBe("会话用量")
  expect(dialog()!.querySelector("progress")!.value).toBe(0.010142)
  expect(dialog()!.textContent).toContain("10.1K / 1M")
  expect(dialog()!.textContent).toContain("分项单独估算")
  expect(dialog()!.textContent).not.toMatch(/费用|价格|¥|\$/)
  expect(rows()).toEqual({
    预计下次请求: "10,142",
    上次请求实测: "10,129",
    上下文窗口: "1,000,000",
    系统: "1,467",
    工具: "5,157",
    消息: "2,038",
    累计输入: "10,129",
    未缓存输入: "10,129",
    读取缓存: "0",
    写入缓存: "0",
    缓存命中率: "0%",
    累计输出: "2",
    对话轮数: "1",
    模型耗时: "1,314 ms",
    工具耗时: "0 ms",
  })
  dialog()!.querySelector("button")!.click()
  expect(dialog()).toBeNull()
  expect(input.value).toBe("保留这条消息")
  expect(api.send).not.toHaveBeenCalled()
})

it("同一订阅下实时替换整个投影，不沿用旧比例或明细", () => {
  snapshot()
  usage({ pressureTokens: 840, contextWindow: 1000, uncachedInput: 1, cacheRead: 6, cacheWrite: 1 })
  expect(trigger.getAttribute("aria-label")).toContain("上次请求实测 84%")
  expect(trigger.querySelector("[data-tone=medium]")).toBeTruthy()
  trigger.click()
  const opened = dialog()!
  expect(rows()).toMatchObject({ 累计输入: "8", 缓存命中率: "75%" })
  snapshot()
  usage({ projectedTokens: 0, pressureTokens: 840, contextWindow: 1000, cacheRead: 0 })
  expect(dialog()).toBe(opened)
  expect(trigger.textContent).toBe("≈0%")
  expect(rows()).toEqual({
    预计下次请求: "0",
    上次请求实测: "840",
    上下文窗口: "1,000",
    累计输入: "0",
    读取缓存: "0",
  })
  usage({ pressureTokens: 1, contextWindow: 1000 })
  expect(trigger.textContent).toBe("<1%")
  usage({ projectedTokens: 1200, contextWindow: 1000 })
  expect(trigger.textContent).toBe("≈100%")
  expect(rows().预计下次请求).toBe("1,200")
  expect(opened.textContent).toContain("上下文占用较高")
  usage({ output: 0, contextWindow: 0 })
  expect(trigger.textContent).toBe("")
  expect(trigger.getAttribute("aria-label")).toBe("查看会话用量")
  expect(opened.querySelector("progress")).toBeNull()
  expect(rows()).toEqual({ 累计输出: "0", 上下文窗口: "0" })
  usage({ cacheRead: 4 })
  expect(rows()).toEqual({ 累计输入: "4", 读取缓存: "4", 缓存命中率: "100%" })
  usage({})
  expect(dialog()).toBeNull()
  expect(trigger.hidden).toBe(true)
  usage({ turns: 0 })
  expect(trigger.hidden).toBe(false)
  usage()
  expect(trigger.hidden).toBe(true)
})

it.each(["换会话", "换订阅", "断线", "重同步", "重置主机"])("%s时关闭旧用量并忽略迟到事件", reason => {
  usage({ turns: 3 })
  expect(trigger.hidden).toBe(true)
  snapshot()
  usage({ turns: 1 }, "s", "other")
  usage({ turns: 2 }, "other")
  expect(trigger.hidden).toBe(true)
  usage({ pressureTokens: 9, contextWindow: 10 })
  trigger.click()
  expect(dialog()).toBeTruthy()
  if (reason === "换会话") chat.open("b")
  if (reason === "换订阅") snapshot("other")
  if (reason === "断线") emit({ type: "disconnected", sessionId: "a" })
  if (reason === "重同步") emit({ type: "reset", sessionId: "a" })
  if (reason === "重置主机") chat.reset()
  usage({ turns: 4 })
  trigger.click()
  expect(trigger.hidden).toBe(true)
  expect(trigger.title).toBe("")
  expect(dialog()).toBeNull()
})

it("上下文数值与原版共用十进制 K/M 单位", () => {
  expect([0, 999, 1000, 8421, 15000, 500000, 999999, 1048576].map(formatTokens)).toEqual([
    "0",
    "999",
    "1K",
    "8.4K",
    "15K",
    "500K",
    "1M",
    "1.05M",
  ])
})
