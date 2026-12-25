// @vitest-environment jsdom
import { afterEach, beforeAll, beforeEach, expect, it, vi } from "vitest"
import type { ToolContext } from "../shell"
import { porch } from "./porch"
import type { Card, Postcard, State, Visit } from "./porchView"

const run = vi.hoisted(() => vi.fn())
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({ Porch: run }))
vi.mock("../api", () => ({ api: {} }))

const mine: Card = {
  fishId: "self",
  fishName: "小芋",
  ownerAlias: "澜",
  publicPersona: "在海边散步",
  tags: ["绿茶"],
  greetingLine: "你好",
}
const peer: Card = { ...mine, fishId: "neighbor", fishName: "潮", ownerAlias: "雨", tags: ["海风"] }
const neighbor = { card: peer, pinned: false, pairedAt: 41000, visitsToday: 0 }
const visit: Visit = {
  id: "trip",
  peer,
  own: mine,
  role: "guest",
  phase: "active",
  deadline: 42000,
  transcript: [{ speaker: "guest", text: "下午好" }],
  gift: "shell",
  guestGift: "珊瑚色的贝壳",
  hostGift: "",
  note: "秋天",
  needsReply: false,
}
const post: Postcard = {
  id: "letter",
  guest: peer,
  host: mine,
  kind: "received",
  at: 41000,
  report: "一同散步",
  guestGift: "珊瑚色的贝壳",
  hostGift: "石头",
  transcript: visit.transcript,
  read: false,
  kept: false,
}
const state: State = {
  fishId: "self",
  card: mine,
  hidden: false,
  hostingPending: false,
  sharePulse: false,
  receiveGuests: true,
  hostDailyCap: 5,
  perNeighborDailyCap: 1,
  neighbors: [neighbor],
  pendingPairs: [],
  visits: [],
  postcards: [],
  outbox: 0,
}
const channel = { endpoint: "https://model.invalid", model: "fixture", key: "sample" }
let root: HTMLElement
let dispose: ReturnType<typeof porch.mount>
const settle = () => vi.advanceTimersByTimeAsync(0)
const dialog = () => document.querySelector("dialog")!
const control = (label: string) =>
  [...document.querySelectorAll<HTMLButtonElement>("button:not([hidden])")].find(
    b => b.textContent === label || b.getAttribute("aria-label") === label,
  )
const click = (label: string) => control(label)!.click()
const input = (label: string, value: string) => {
  const node = document.querySelector<HTMLInputElement>('input[aria-label="' + label + '"]')!
  node.value = value
  node.dispatchEvent(new Event("input"))
  return node
}
function connect() {
  input("OpenAI 兼容地址", channel.endpoint)
  input("模型名称", channel.model)
  return input("API 密钥（可选）", channel.key)
}
const calls = (action: string) => run.mock.calls.filter(([a]) => a === action)
async function mount(overrides: Partial<State> = {}) {
  run.mockResolvedValueOnce({ ...state, ...overrides })
  dispose = porch.mount(root, {} as ToolContext)
  await settle()
}
function pending() {
  let resolve!: (s: unknown) => void
  const promise = Object.assign(new Promise(done => (resolve = done)), { cancel: vi.fn() })
  run.mockReturnValueOnce(promise)
  return { resolve, cancel: promise.cancel }
}
beforeAll(() => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
})
beforeEach(() => {
  vi.useFakeTimers()
  vi.resetAllMocks()
  root = document.createElement("div")
  root.className = "tool-page"
  document.body.replaceChildren(root)
})
afterEach(() => {
  dispose?.()
  vi.restoreAllMocks()
  vi.useRealTimers()
  document.body.replaceChildren()
})

it("leaves a blank porch offline and requires review before publishing its first public card", async () => {
  await mount({ card: undefined, neighbors: [] })
  expect(run.mock.calls).toEqual([["state", {}]])
  expect(control("收发信件")).toBeUndefined()
  expect(control("结契码")).toBeUndefined()
  click("添加")
  input("她的名字", "鱼".repeat(25))
  click("核对内容")
  expect(dialog().textContent).toContain("请检查名片")
  input("她的名字", "🐟".repeat(24))
  input("一句话介绍", "token=fixture")
  click("核对内容")
  expect(dialog().textContent).toContain("私密信息")
  expect(dialog().textContent).not.toContain("fixture")
  input("一句话介绍", "喝茶")
  input("兴趣标签", "夜，茶、花")
  click("核对内容")
  expect(dialog().textContent).toContain("go.chimneys.ai")
  expect(run).toHaveBeenCalledOnce()
  run.mockResolvedValueOnce({ ...state, hostingPending: true, outbox: 1, issue: "social/offline" })
  click("确认发布")
  await settle()
  expect(calls("publish")).toEqual([
    [
      "publish",
      {
        card: {
          fishId: "self",
          fishName: "🐟".repeat(24),
          ownerAlias: "",
          publicPersona: "喝茶",
          greetingLine: "",
          tags: ["夜", "茶", "花"],
        },
      },
    ],
  ])
  expect(root.textContent).toContain("待投递消息 · 1")
  expect(root.textContent).toContain("连不上海面")
  expect(control("结契码")).toBeUndefined()
  expect(control("结契新邻居")).toBeUndefined()
  expect(control("收发信件")).toBeTruthy()
})

it("keeps generated suggestions editable and clears credentials on endpoint change and disposal", async () => {
  await mount()
  click("编辑")
  click("替她草拟一张")
  expect(run).toHaveBeenCalledOnce()
  click("替她草拟一张")
  expect(dialog().textContent).toContain("请检查模型地址")
  const key = connect()
  expect(key.type).toBe("password")
  input("OpenAI 兼容地址", "https://another.invalid")
  expect(key.value).toBe("")
  connect()
  run.mockResolvedValueOnce({ ...state, draft: { ...mine, publicPersona: "唱歌" } })
  click("替她草拟一张")
  await settle()
  expect(calls("draft")).toEqual([["draft", { card: mine, channel, lang: "zh" }]])
  expect(dialog().querySelector<HTMLInputElement>('[aria-label="一句话介绍"]')?.value).toBe("唱歌")
  expect(calls("publish")).toHaveLength(0)
  expect(document.body.textContent).not.toContain(channel.key)
  expect(localStorage.length + sessionStorage.length).toBe(0)
  dispose?.()
  expect(key.value).toBe("")
  expect(dialog()).toBeNull()
})

it("issues only on demand, never echoes invitation data and ignores an abandoned preview", async () => {
  await mount()
  click("结契码")
  expect(dialog().textContent).toContain("30 分钟")
  click("取消")
  expect(run).toHaveBeenCalledOnce()
  click("结契码")
  run.mockResolvedValueOnce({ ...state, expiresAt: 74000, unused: "fixture-private" })
  click("确定")
  await settle()
  expect(calls("invite")).toEqual([["invite", {}]])
  expect(dialog().textContent).toContain("到期")
  expect(document.body.textContent).not.toContain("fixture-private")
  click("知道了")
  click("结契新邻居")
  expect(dialog().textContent).toContain("剪贴板")
  const task = pending()
  click("确定")
  dialog().close()
  task.resolve({ ...state, preview: peer })
  await settle()
  expect(dialog()).toBeNull()
  expect(calls("accept")).toHaveLength(0)
})

it("shows both cards, sends only the previewed identity, then shows waiting and refused replies", async () => {
  await mount({ neighbors: [] })
  click("结契新邻居")
  run.mockResolvedValueOnce({ ...state, neighbors: [], preview: peer })
  click("确定")
  await settle()
  expect(dialog().textContent).toContain(peer.fishName)
  expect(dialog().textContent).toContain(mine.fishName)
  expect(calls("accept")).toHaveLength(0)
  const item = { card: peer, sentAt: 42000 }
  const task = pending()
  click("发送名片和结契请求")
  click("发送名片和结契请求")
  task.resolve({ ...state, neighbors: [], pendingPairs: [item] })
  await settle()
  expect(calls("accept")).toEqual([["accept", { fishId: "neighbor" }]])
  expect(root.textContent).toContain("等对方回应")
  click("收发信件")
  expect(dialog().textContent).toContain("自动回应结契请求")
  expect(calls("sync")).toHaveLength(0)
  run.mockResolvedValueOnce({ ...state, neighbors: [], pendingPairs: [{ ...item, refused: "inviteExpired" }] })
  click("确定")
  await settle()
  expect(root.textContent).toContain("结契码过期")
  click("移除")
  run.mockResolvedValueOnce({ ...state, neighbors: [] })
  click("确定")
  await settle()
  expect(calls("dismiss")).toEqual([["dismiss", { fishId: "neighbor" }]])
})

it("allows pulse only by opt-in, while visible and not hidden, every three minutes", async () => {
  const visible = vi.spyOn(document, "hidden", "get").mockReturnValue(false)
  await mount()
  click("参与同频统计 · 启用")
  expect(run).toHaveBeenCalledOnce()
  const shared = { ...state, sharePulse: true }
  run.mockResolvedValueOnce(shared).mockResolvedValue({ ...shared, pulse: { online: 3, today: 14 } })
  click("确定")
  await settle()
  expect(calls("pulse")).toHaveLength(1)
  expect(root.textContent).toContain("3 位同频")
  await vi.advanceTimersByTimeAsync(180000)
  expect(calls("pulse")).toHaveLength(2)
  visible.mockReturnValue(true)
  document.dispatchEvent(new Event("visibilitychange"))
  await vi.advanceTimersByTimeAsync(180000)
  expect(calls("pulse")).toHaveLength(2)
  visible.mockReturnValue(false)
  document.dispatchEvent(new Event("visibilitychange"))
  await settle()
  expect(calls("pulse")).toHaveLength(3)
  click("深潜隐身 · 启用")
  run.mockResolvedValueOnce({ ...shared, hidden: true })
  click("确定")
  await settle()
  await vi.advanceTimersByTimeAsync(180000)
  expect(calls("pulse")).toHaveLength(3)
  expect(control("结契码")).toBeUndefined()
  click("邻居")
  expect(control("串门")).toBeUndefined()
  click("深潜隐身 · 停用")
  expect(dialog().textContent).toContain("go.chimneys.ai")
  click("取消")
  expect(calls("hidden")).toHaveLength(1)
})

it("keeps caps and host settings anchored to confirmed state on failure", async () => {
  await mount()
  const selectors = () => root.querySelectorAll("select")
  const first = selectors()[0]
  expect(first.value).toBe("5")
  run.mockRejectedValueOnce(new Error("untrusted private details"))
  first.value = "10"
  first.dispatchEvent(new Event("change"))
  await settle()
  expect(first.value).toBe("5")
  expect(root.textContent).not.toContain("private details")
  expect(calls("hostDailyCap")).toEqual([["hostDailyCap", { cap: 10 }]])
  run.mockResolvedValueOnce({ ...state, perNeighborDailyCap: null })
  selectors()[1].value = ""
  selectors()[1].dispatchEvent(new Event("change"))
  await settle()
  expect(calls("perNeighborDailyCap")).toEqual([["perNeighborDailyCap", { cap: null }]])
  run.mockResolvedValueOnce({ ...state, receiveGuests: false })
  click("她自己接待客人 · 停用")
  await settle()
  expect(calls("receiveGuests")).toEqual([["receiveGuests", { on: false }]])
  expect(selectors().length).toBe(1)
})

it("filters locally, respects daily caps and confirms blocking the selected neighbor", async () => {
  const others = Array.from({ length: 5 }, (_, index) => ({
    ...neighbor,
    card: { ...mine, fishId: "peer" + index },
  }))
  const peers = [...others, { ...neighbor, visitsToday: 1 }]
  await mount({ neighbors: peers })
  click("邻居")
  input("找邻居：名字、称呼或标签", "海风")
  expect(control("串门")?.disabled).toBe(true)
  run.mockResolvedValueOnce({ ...state, neighbors: [{ ...neighbor, pinned: true }, ...others] })
  click("置顶")
  await settle()
  expect(calls("pin")).toEqual([["pin", { fishId: "neighbor", on: true }]])
  expect(control("取消置顶")).toBeTruthy()
  click("解除，并不再往来")
  expect(dialog().textContent).toContain("未投递消息")
  expect(calls("block")).toHaveLength(0)
  run.mockResolvedValueOnce({ ...state, neighbors: others })
  click("确定")
  await settle()
  expect(calls("block")).toEqual([["block", { fishId: "neighbor" }]])
  expect(root.textContent).toContain("没有匹配的邻居")
})

it("marks a postcard read on open, keeps it, and allows a reviewed return visit", async () => {
  await mount({ postcards: [post] })
  run.mockResolvedValueOnce({ ...state, postcards: [{ ...post, read: true }] })
  root.querySelector<HTMLButtonElement>(".porch-post")!.click()
  await settle()
  expect(calls("read")).toEqual([["read", { id: "letter" }]])
  expect(dialog().textContent).toContain("珊瑚色的贝壳")
  expect(dialog().textContent).toContain("下午好")
  run.mockResolvedValueOnce({ ...state, postcards: [{ ...post, read: true, kept: true }] })
  click("收进手账本")
  await settle()
  expect(calls("keep")).toEqual([["keep", { id: "letter" }]])
  click("手账本")
  root.querySelector<HTMLButtonElement>(".porch-post")!.click()
  click("派她回访")
  expect(dialog().textContent).toContain("可能产生费用")
  expect(calls("visit")).toHaveLength(0)
  const note = "👩🏽‍💻".repeat(40)
  input("顺便带句话", note + "多")
  click("出发去串门")
  expect(dialog().textContent).toContain("内容过长")
  input("顺便带句话", note)
  connect()
  dialog().querySelector("select")!.value = "shell"
  run.mockResolvedValueOnce({ ...state, visits: [visit] })
  click("出发去串门")
  await settle()
  expect(calls("visit")).toEqual([["visit", { gift: "shell", fishId: "neighbor", note, channel, lang: "zh" }]])
  expect(control("继续")).toBeUndefined()
  expect(root.textContent).toContain("等潮回话")
})

it("discards stale approval and reloads only local state before asking the user again", async () => {
  await mount()
  click("邻居")
  click("串门")
  connect()
  run
    .mockRejectedValueOnce(new Error("social/stale"))
    .mockResolvedValueOnce({ ...state, neighbors: [{ ...neighbor, card: { ...peer, fishName: "海浪" } }] })
  click("出发去串门")
  await settle()
  expect(run.mock.calls.map(c => c[0])).toEqual(["state", "visit", "state"])
  expect(dialog()).toBeNull()
  expect(root.textContent).toContain("已重新读取")
  expect(root.textContent).toContain("海浪")
})

it("completes fallback in two explicit steps with the cards captured at visit time", async () => {
  const trip = { ...visit, phase: "fallback", needsReply: true } as const
  await mount({ card: { ...mine, fishName: "新名字" }, visits: [trip] })
  click("继续")
  expect(dialog().textContent).toContain(mine.fishName)
  expect(dialog().textContent).not.toContain("新名字")
  expect(dialog().textContent).toContain("再次确认")
  connect()
  run.mockResolvedValueOnce({ ...state, visits: [{ ...trip, phase: "closed" }] })
  click("补全对话")
  await settle()
  expect(calls("continue")).toEqual([["continue", { id: trip.id, channel, lang: "zh" }]])
  expect(dialog()).toBeNull()
  click("继续")
  run.mockResolvedValueOnce({ ...state, postcards: [post] })
  click("生成并发送")
  await settle()
  expect(calls("continue")).toHaveLength(2)
  expect(root.textContent).toContain(post.report)
})

it("distinguishes a local host journal from an outgoing reply and guards cancellation", async () => {
  await mount({ visits: [{ ...visit, role: "host", phase: "closed", needsReply: true }] })
  click("继续")
  expect(dialog().textContent).toContain("不寄给邻居")
  expect(control("生成并发送")).toBeUndefined()
  dialog().close()
  click("结束串门")
  expect(dialog().textContent).toContain("无法收回")
  run.mockResolvedValueOnce(state)
  click("确定")
  await settle()
  expect(calls("continue")).toHaveLength(0)
  expect(calls("cancelVisit")).toEqual([["cancelVisit", { id: "trip" }]])
})

it.each(["stop", "close", "unmount"])(
  "cancels in-flight generation on %s and ignores a late result",
  async mode => {
    await mount({ visits: [{ ...visit, needsReply: true }] })
    click("继续")
    const key = connect()
    const task = pending()
    click("生成并发送")
    if (mode === "stop") click("停止生成")
    if (mode === "close") dialog().close()
    if (mode === "unmount") dispose?.()
    expect(task.cancel).toHaveBeenCalledOnce()
    run.mockResolvedValueOnce(state)
    task.resolve({ ...state, card: { ...mine, fishName: "late" } })
    await settle()
    expect(root.textContent).not.toContain("late")
    expect(calls("continue")).toHaveLength(1)
    expect(calls("state")).toHaveLength(mode === "unmount" ? 1 : 2)
    if (mode === "unmount") expect(key.value).toBe("")
    expect(dialog()).toBeNull()
  },
)

it("shows a verified island number on the peer card and mail without presenting self-asserted handles or links", async () => {
  const verified = {
    ...peer,
    island: { serialNo: 42 },
    githubLogin: "unverified",
    greetingLine: "<a href='https://example.invalid'>hi</a>",
  }
  await mount({
    postcards: [{ ...post, guest: verified, read: true }],
    neighbors: [
      { ...neighbor, card: verified },
      { ...neighbor, card: { ...peer, fishId: "other", githubLogin: "unverified" } },
    ],
  })
  expect(root.querySelector(".porch-stamp")?.textContent).toBe("第 00042 号鲸屿")
  root.querySelector<HTMLButtonElement>(".porch-post")!.click()
  expect(dialog().querySelector(".porch-stamp")?.textContent).toBe("第 00042 号鲸屿")
  dialog().close()
  click("邻居")
  expect(root.querySelectorAll(".porch-stamp")).toHaveLength(1)
  expect(root.textContent).not.toContain("unverified")
  expect(root.querySelector("a")).toBeNull()
})
