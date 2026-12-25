// @vitest-environment jsdom
import { afterEach, beforeAll, beforeEach, expect, it, vi } from "vitest"
import type { ToolContext } from "../shell"
import { porch } from "./porch"

const request = vi.hoisted(() => vi.fn())
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({ Porch: request }))
vi.mock("../api", () => ({ api: {} }))

const card = { fishId: "mine", fishName: "蓝", publicPersona: "散步", greetingLine: "早安", tags: ["泡泡"] }
const snapshot = {
  fishId: card.fishId,
  card,
  visitDays: 3,
  neighbors: [],
  postcards: [],
  visits: [],
  pendingPairs: [],
}
const channel = { endpoint: "https://model.invalid", model: "test", key: "test-only" }
const button = (text: string) =>
  [...document.querySelectorAll<HTMLButtonElement>("button:not([hidden])")].find(
    b => b.textContent === text || b.getAttribute("aria-label") === text,
  )
const click = (text: string) => button(text)!.click()
const settle = () => vi.advanceTimersByTimeAsync(0)
const order = () => request.mock.calls.map(([op]) => op)
let dispose: ReturnType<typeof porch.mount>
let hidden = false

async function mount(overrides: Record<string, unknown> = {}) {
  request.mockResolvedValueOnce({ ...snapshot, ...overrides }).mockResolvedValue(snapshot)
  dispose = porch.mount(document.body, {} as ToolContext)
  await settle()
  document.querySelector<HTMLDetailsElement>(".porch-prefs")!.open = true
}
function visible(on: boolean) {
  hidden = !on
  document.dispatchEvent(new Event("visibilitychange"))
}
function review() {
  click("启用本页自动串门")
  const [address, model, key] = document.querySelectorAll<HTMLInputElement>(".porch-model input")
  address.value = channel.endpoint
  model.value = channel.model
  key.value = channel.key
  return { address, model, key }
}
function deferred() {
  let resolve!: (value: unknown) => void
  const promise = Object.assign(new Promise(done => (resolve = done)), { cancel: vi.fn() })
  request.mockReturnValueOnce(promise)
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
  hidden = false
  vi.spyOn(document, "hidden", "get").mockImplementation(() => hidden)
})
afterEach(() => {
  dispose?.()
  document.body.replaceChildren()
  vi.restoreAllMocks()
  vi.useRealTimers()
})

it("persists only the reviewed pace and leaves ordinary synchronization model-free", async () => {
  await mount({ visitDays: 0 })
  expect(button("启用本页自动串门")).toBeUndefined()
  click("只在我派她去时")
  const choice = document.querySelector("dialog select") as HTMLSelectElement
  expect([...choice.options].map(v => v.value)).toEqual(["0", "1", "3", "7", "custom"])
  choice.value = "custom"
  choice.dispatchEvent(new Event("change"))
  const custom = document.querySelector<HTMLInputElement>("dialog input")!
  for (const invalid of ["", "1", "2.5", "31"]) {
    custom.value = invalid
    click("保存")
    expect(order()).toEqual(["state"])
  }
  custom.value = "30"
  request.mockResolvedValueOnce({ ...snapshot, visitDays: 30 })
  click("保存")
  await settle()
  expect(button("每 30 天")).toBeDefined()
  visible(false)
  visible(true)
  click("收发信件")
  expect(document.querySelector("dialog")!.textContent).toContain("不会调用模型")
  click("确定")
  await settle()
  expect(request.mock.calls).toEqual([
    ["state", {}],
    ["pace", { fishId: "mine", days: 30 }],
    ["sync", {}],
  ])
})

it("shows the public card and possible new neighbors, requires consent, then checks once per eligible trigger", async () => {
  await mount()
  click("启用本页自动串门")
  click("同意并立即检查")
  expect(document.querySelector("dialog")!.textContent).toContain("请检查模型地址")
  click("取消")
  const { key } = review()
  const text = document.querySelector("dialog")!.textContent
  for (const scope of ["蓝", "早安", "可能新增邻居", "开场信", "可能产生费用", "每次回信仍需确认", "每 3 天"])
    expect(text).toContain(scope)
  expect(text).not.toContain(channel.key)
  expect(order()).toEqual(["state"])
  request.mockResolvedValueOnce({ ...snapshot, autoVisited: true, issue: "social/offline", outbox: 1 })
  click("同意并立即检查")
  await settle()
  expect(document.body.textContent).toContain("已出发")
  expect(document.body.textContent).toContain("待投递消息 · 1")
  expect(document.body.textContent).toContain("连不上海面")
  expect(button("收发信件")).toBeUndefined()
  visible(true)
  visible(false)
  await vi.advanceTimersByTimeAsync(600000)
  expect(order()).toEqual(["state", "autoSync"])
  visible(true)
  visible(true)
  await settle()
  expect(document.body.textContent).toContain("本次未出发")
  click("收发信件并检查串门")
  visible(false)
  visible(true)
  expect(order()).toEqual(["state", "autoSync", "autoSync"])
  click("确定")
  await settle()
  expect(request.mock.calls.slice(1)).toEqual(
    Array(3).fill(["autoSync", { fishId: "mine", days: 3, consent: true, lang: "zh", channel }]),
  )
  dispose?.()
  expect(key.value).toBe("")
  visible(false)
  visible(true)
  expect(request).toHaveBeenCalledTimes(4)
})

it.each([{ hidden: true }, { hostingPending: true }, { card: undefined }])(
  "blocks authorization for a non-public card %o",
  async overrides => {
    await mount(overrides)
    expect(button("启用本页自动串门")).toBeUndefined()
    expect(order()).toEqual(["state"])
  },
)

it.each(["address", "model", "key", "silent"] as const)(
  "revokes approval after changing %s without sending again",
  async field => {
    await mount()
    const inputs = review()
    click("同意并立即检查")
    await settle()
    const edited = field === "silent" ? inputs.key : inputs[field]
    edited.value += "x"
    if (field !== "silent") edited.dispatchEvent(new Event("input"))
    if (field === "address") expect(inputs.key.value).toBe("")
    visible(false)
    visible(true)
    expect(button("停用自动串门")).toBeUndefined()
    expect(button("收发信件")).toBeDefined()
    expect(order()).toEqual(["state", "autoSync"])
  },
)

it.each(["stop", "dispose", "stale", "failed"] as const)(
  "does not replay an uncertain visit after %s",
  async mode => {
    await mount()
    const { key } = review()
    const error = mode === "stale" ? "social/stale" : mode === "failed" ? "social/visitFailed" : ""
    if (error) request.mockRejectedValueOnce(new Error(error))
    const waiting = error ? undefined : deferred()
    click("同意并立即检查")
    visible(false)
    visible(true)
    if (waiting) {
      if (mode === "dispose") dispose?.()
      else click("停用自动串门")
      expect(waiting.cancel).toHaveBeenCalledOnce()
      waiting.resolve({ ...snapshot, autoVisited: true })
    }
    await settle()
    visible(false)
    visible(true)
    expect(order()).toEqual(mode === "dispose" ? ["state", "autoSync"] : ["state", "autoSync", "state"])
    if (mode === "dispose") expect(key.value).toBe("")
    else {
      expect(document.body.textContent).not.toContain("已出发")
      expect(button("停用自动串门")).toBeUndefined()
      expect(button("收发信件")).toBeDefined()
      expect(document.querySelector('[role="alert"]')?.textContent).toBeTruthy()
    }
  },
)

it.each([{ fishId: "new" }, { hidden: true }, { visitDays: 7 }, { card: { ...card, fishName: "new" } }])(
  "binds approval to the same visible card, identity and pace %o",
  async diff => {
    await mount()
    review()
    request.mockResolvedValueOnce({ ...snapshot, ...diff })
    click("同意并立即检查")
    await settle()
    visible(false)
    visible(true)
    expect(order()).toEqual(["state", "autoSync"])
    expect(button("停用自动串门")).toBeUndefined()
  },
)

it.each(["pace", "hidden"])("revokes before changing %s, even when the write fails", async action => {
  await mount()
  review()
  click("同意并立即检查")
  await settle()
  if (action === "pace") {
    click("每 3 天")
    const choice = document.querySelector<HTMLSelectElement>("dialog select")!
    choice.value = "0"
    choice.dispatchEvent(new Event("change"))
  } else click("深潜隐身 · 启用")
  request.mockRejectedValueOnce(new Error("social/storage"))
  click(action === "pace" ? "保存" : "确定")
  await settle()
  expect(document.querySelector("dialog")!.textContent).toContain("无法读取或保存")
  click("取消")
  visible(false)
  visible(true)
  expect(order()).toEqual(["state", "autoSync", action])
  expect(button("每 3 天")).toBeDefined()
  expect(button("停用自动串门")).toBeUndefined()
  expect(button("收发信件")).toBeDefined()
})
