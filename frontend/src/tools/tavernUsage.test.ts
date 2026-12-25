// @vitest-environment jsdom
import { afterEach, beforeAll, beforeEach, expect, it, vi } from "vitest"
import type { ToolContext } from "../shell"
import { tavern } from "./tavern"

const service = vi.hoisted(() => ({
  Live2D: vi.fn(),
  TavernShelf: vi.fn(),
  TavernPersonas: vi.fn(),
  TavernChat: vi.fn(),
  TavernPathUsage: vi.fn(),
}))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("../api", () => ({ api: {} }))
vi.mock("@wailsio/runtime", () => ({ Events: {}, System: { IsMobile: () => false } }))

const card = { id: "pine", name: "Pine" }
const shelf = [
  {
    card,
    chats: [
      { id: "one", updatedAt: 1 },
      { id: "nil", updatedAt: 0 },
    ],
  },
  { card: { id: "rose", name: "Rose" }, chats: [{ id: "two", updatedAt: 2, groupTitle: "Forest" }] },
  { card: { id: "wind", name: "Wind" }, chats: null },
]
const bucket = {
  model: "Alpha",
  utcHour: 4,
  utcWeekday: 3,
  promptTokens: 20,
  cacheHitTokens: 15,
  completionTokens: 5,
  replyCount: 2,
}
const q = <T extends HTMLElement = HTMLButtonElement>(css: string) => document.querySelector<T>(css)!
const tick = () => vi.advanceTimersByTimeAsync(0)
const click = async (css: string) => {
  q(css).click()
  await tick()
}
const launch = () => click(".tavern-usage-open")
const all = () => click(".tavern-usage-all")
const metric = (key: string, css = ".tavern-usage-total") => q(css + ' [data-metric="' + key + '"]').textContent
let dispose: ReturnType<typeof tavern.mount>
beforeAll(() => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
})
beforeEach(async () => {
  vi.resetAllMocks()
  vi.useFakeTimers()
  service.Live2D.mockResolvedValue({ installed: false })
  service.TavernPersonas.mockResolvedValue({ personas: [], defaultPersonaId: "" })
  service.TavernShelf.mockResolvedValue(shelf)
  service.TavernChat.mockResolvedValue({
    id: "one",
    user: "Guest",
    messages: [
      { role: "user", content: "Hi", usage: bucket },
      { role: "assistant", content: "Hello", usage: bucket },
    ],
  })
  service.TavernPathUsage.mockResolvedValue([bucket])
  document.body.innerHTML = "<section id='root'></section><div id='notice'></div>"
  dispose = tavern.mount(q("#root"), {} as ToolContext)
  await tick()
})
afterEach(() => {
  dispose?.()
  document.body.replaceChildren()
  vi.useRealTimers()
})

it("counts reported replies including hidden ones once, never adds visible messages or cached input again", async () => {
  expect(service.TavernPathUsage).not.toHaveBeenCalled()
  service.TavernPathUsage.mockResolvedValueOnce([
    bucket,
    { ...bucket, utcHour: 5 },
    { ...bucket, model: "<i>Beta</i>", replyCount: 1 },
  ])
  await launch()
  expect(service.TavernShelf).toHaveBeenCalledTimes(1)
  expect(service.TavernPathUsage.mock.calls).toEqual([["pine", "one"]])
  expect(metric("tokens")).toBe("75")
  expect(metric("prompt")).toBe("60")
  expect(metric("completion")).toBe("15")
  expect(metric("cache")).toBe("45")
  expect(metric("rate")).toBe("75%")
  expect(metric("replies")).toBe("5")
  expect(document.querySelectorAll(".tavern-usage-model")).toHaveLength(2)
  expect(q(".tavern-usage-model summary").textContent).toContain("Alpha")
  expect(q(".tavern-usage").textContent).toContain("<i>Beta</i>")
  expect(q(".tavern-usage-model i")).toBeNull()
  await click(".tavern-usage-model summary")
  expect(metric("tokens", ".tavern-usage-model")).toBe("50")
  expect(metric("replies", ".tavern-usage-model")).toBe("4")
})

it("reads a fresh shelf on demand and ranks by input + output, omitting unreported chats", async () => {
  await launch()
  service.TavernPathUsage.mockResolvedValueOnce([bucket])
    .mockResolvedValueOnce(null)
    .mockResolvedValueOnce([{ ...bucket, promptTokens: 25, cacheHitTokens: 0 }])
  await all()
  expect(service.TavernShelf).toHaveBeenCalledTimes(2)
  expect(service.TavernPathUsage.mock.calls.slice(1)).toEqual([
    ["pine", "one"],
    ["pine", "nil"],
    ["rose", "two"],
  ])
  expect(service.TavernChat).toHaveBeenCalledTimes(1)
  expect(metric("tokens")).toBe("55")
  expect(metric("rate")).toBe("33%")
  expect(q(".tavern-usage-rank").textContent).toContain("Forest")
  expect([...document.querySelectorAll<HTMLElement>(".tavern-usage-rank")].map(item => item.dataset.chat)).toEqual(
    ["two", "one"],
  )
  await click(".tavern-usage-model summary")
  expect(metric("prompt", ".tavern-usage-model")).toBe("45")
  await click(".tavern-usage-rank summary")
  expect(metric("prompt", ".tavern-usage-rank")).toBe("25")
})

it("distinguishes missing reports from reported zeros", async () => {
  service.TavernPathUsage.mockResolvedValueOnce(null)
  await launch()
  expect(q(".tavern-usage-empty")).toBeTruthy()
  expect(q(".tavern-usage-total")).toBeNull()
  service.TavernPathUsage.mockResolvedValue([
    { ...bucket, model: "", promptTokens: 0, cacheHitTokens: 0, completionTokens: 0 },
  ])
  await all()
  expect(q(".tavern-usage-model").textContent).toContain("未指定模型")
  expect(metric("tokens")).toBe("0")
  expect(metric("rate")).toBe("—")
})

it("never presents incomplete totals as a full ranking and lets the user retry", async () => {
  await launch()
  service.TavernPathUsage.mockResolvedValueOnce([bucket]).mockRejectedValueOnce(Error("local/private/path"))
  await all()
  expect(q(".tavern-usage-total")).toBeNull()
  expect(q(".tavern-usage .problem").textContent).not.toContain("private")
  await click(".tavern-usage-body button")
  expect(metric("tokens")).toBe("75")
})

it.each(["close", "switch", "dispose"])("stops serial reading on %s and ignores late replies", async event => {
  await launch()
  let finish!: (value: unknown) => void
  const pending = Object.assign(
    new Promise(resolve => {
      finish = resolve
    }),
    { cancel: vi.fn() },
  )
  service.TavernPathUsage.mockReturnValueOnce(pending)
  await all()
  expect(service.TavernPathUsage).toHaveBeenCalledTimes(2)
  if (event === "close") q<HTMLDialogElement>("dialog.tavern-usage").close()
  if (event === "switch") await click(".tavern-usage-current")
  if (event === "dispose") {
    dispose?.()
    dispose = undefined
  }
  expect(pending.cancel).toHaveBeenCalledOnce()
  finish([bucket, bucket])
  await tick()
  expect(service.TavernPathUsage).toHaveBeenCalledTimes(event === "switch" ? 3 : 2)
  if (event === "switch") expect(metric("tokens")).toBe("25")
  else expect(q(".tavern-usage")).toBeNull()
})
