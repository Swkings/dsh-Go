// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import type { ToolContext } from "../shell"
import { companion } from "./companion"

const { Companion, on } = vi.hoisted(() => ({ Companion: vi.fn(), on: vi.fn() }))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({ Companion }))
vi.mock("@wailsio/runtime", () => ({ Events: { On: on } }))
vi.mock("../api", () => ({ api: {} }))

const snapshot = {
  connection: "first",
  storeId: "book",
  revision: 1,
  state: { energy: 0.5, closeness: 0.6, valence: 0.7, activity: "idle", activityUntil: null },
  asOf: 1000,
  capabilities: {},
}
const sample = {
  id: "not-for-display",
  runKind: "test",
  result: "succeeded",
  exitCode: 0,
  durationMs: 1001,
  output: "private contents",
  command: "private command",
}
const available = { available: true, generation: "g" }
const off = vi.fn()
let dispose: ReturnType<typeof companion.mount>
let hidden = false
const settle = () => vi.advanceTimersByTimeAsync(0)
const order = () => Companion.mock.calls.map(([operation]) => operation)
const panel = () => document.querySelector<HTMLElement>(".companion-signals")!
const toggle = () => panel().querySelector("button")!
const emit = (data: unknown, index = 0) => on.mock.calls[index][1]({ data })
const visibility = (value: boolean) => {
  hidden = value
  document.dispatchEvent(new Event("visibilitychange"))
}

function pending() {
  let resolve!: (value: unknown) => void
  const request = Object.assign(new Promise(done => (resolve = done)), { cancel: vi.fn() })
  Companion.mockReturnValueOnce(request)
  return { resolve, cancel: request.cancel }
}
async function mount() {
  dispose = companion.mount(document.body, {} as ToolContext)
  await settle()
}

beforeEach(() => {
  vi.resetAllMocks()
  vi.useFakeTimers()
  hidden = false
  vi.spyOn(document, "hidden", "get").mockImplementation(() => hidden)
  on.mockReturnValue(off)
  Companion.mockImplementation(async (operation, input) => {
    if (operation === "state") return snapshot
    if (operation === "signals") return available
    if (operation === "watchSignals") return { watchId: input.watchId }
  })
})
afterEach(() => {
  dispose?.()
  vi.restoreAllMocks()
  vi.useRealTimers()
  document.body.replaceChildren()
})

it("offers no stream on an unsupported host or a failed metadata probe", async () => {
  Companion.mockResolvedValueOnce(snapshot).mockResolvedValueOnce({ available: false, reason: "unsupported" })
  await mount()
  expect(order()).toEqual(["state", "signals"])
  expect(panel().hidden).toBe(true)
  expect(toggle()).toBeNull()
  Companion.mockResolvedValueOnce(snapshot).mockRejectedValueOnce(new Error("private details"))
  document.querySelector<HTMLButtonElement>("button")!.click()
  await settle()
  expect(document.body.textContent).not.toContain("private details")
  expect(panel().hidden).toBe(true)
  expect(on).not.toHaveBeenCalled()
})

it("requests only capabilities before consent and listens on the exact watch before starting", async () => {
  await mount()
  expect(Companion.mock.calls).toEqual([
    ["state", null],
    ["signals", { connection: "first" }],
  ])
  expect(panel().textContent).toContain("不发送给模型")
  expect(on).not.toHaveBeenCalled()
  toggle().click()
  const { watchId } = Companion.mock.calls[2][1]
  expect(on.mock.invocationCallOrder[0]).toBeLessThan(Companion.mock.invocationCallOrder[2])
  expect(on.mock.calls[0][0]).toBe("companion:signals:" + watchId)
  expect(Companion.mock.calls[2]).toEqual([
    "watchSignals",
    { connection: "first", generation: "g", watchId, consent: true },
  ])
  expect(panel().textContent).toContain("正在连接")
  emit({ type: "results", items: [sample] })
  expect(panel().querySelector("li")).toBeNull()
  emit({ type: "ready" })
  emit({
    type: "results",
    items: [sample, { runKind: "build", result: "failed", exitCode: 1, durationMs: 10 }],
    overflow: 2,
  })
  expect(panel().querySelectorAll("li")).toHaveLength(2)
  expect(panel().textContent).toContain("测试数量未知")
  expect(panel().textContent).toContain("退出码 0")
  expect(panel().textContent).toContain("退出码 1")
  expect(panel().textContent).toContain("1.001")
  expect(panel().textContent).toContain("本次有 2 条结果未显示")
  expect(panel().textContent).not.toMatch(/private|not-for-display/)
  emit({
    type: "results",
    items: [{ runKind: "command", result: "not_run", durationMs: null, exitCode: null }],
    overflow: 0,
  })
  expect(panel().querySelectorAll("li")).toHaveLength(1)
  expect(panel().textContent).toContain("没有执行")
  expect(panel().textContent).not.toMatch(/退出码|频率限制|测试数量/)
  emit({ type: "results", items: [], overflow: 0 })
  expect(panel().querySelectorAll("li")).toHaveLength(0)
  toggle().click()
  await settle()
  expect(off).toHaveBeenCalledOnce()
  expect(Companion).toHaveBeenLastCalledWith("stopSignals", { connection: "first", watchId })
})

it.each(["background", "leave", "stop", "switch"])(
  "detaches before the start acknowledgement on %s",
  async action => {
    await mount()
    const start = pending()
    toggle().click()
    const { watchId } = Companion.mock.calls[2][1]
    emit({ type: "ready" })
    emit({ type: "results", items: [sample] })
    expect(panel().querySelector("li")).toBeTruthy()
    if (action === "leave") dispose?.()
    else if (action === "stop") toggle().click()
    else if (action === "background") visibility(true)
    else {
      Companion.mockResolvedValueOnce({ ...snapshot, connection: "second" })
      document.querySelector<HTMLButtonElement>("button")!.click()
      await settle()
    }
    expect(off).toHaveBeenCalledOnce()
    expect(order()).not.toContain("stopSignals")
    expect(start.cancel).not.toHaveBeenCalled()
    emit({ type: "results", items: [sample] })
    expect(panel().querySelector("li")).toBeNull()
    start.resolve({ watchId })
    await settle()
    visibility(false)
    expect(Companion).toHaveBeenLastCalledWith("stopSignals", { connection: "first", watchId })
    expect(on).toHaveBeenCalledOnce()
    if (action !== "leave") {
      toggle().click()
      expect(on).toHaveBeenCalledTimes(2)
      expect(on.mock.calls[1][0]).not.toBe(on.mock.calls[0][0])
      expect(Companion.mock.calls.at(-1)![1].connection).toBe(action === "switch" ? "second" : "first")
      emit({ type: "done", error: "companion/forbidden" })
      expect(toggle().hidden).toBe(false)
    }
  },
)

it("clears results on an early done event and never stops an already retired subscription", async () => {
  await mount()
  const start = pending()
  toggle().click()
  emit({ type: "ready" })
  emit({ type: "results", items: [sample] })
  emit({ type: "done", error: "companion/signals-capacity" })
  expect(panel().textContent).toContain("订阅已满")
  expect(panel().querySelector("li")).toBeNull()
  expect(toggle().hidden).toBe(true)
  start.resolve({ watchId: Companion.mock.calls[2][1].watchId })
  visibility(true)
  await settle()
  expect(off).toHaveBeenCalledOnce()
  expect(order()).toEqual(["state", "signals", "watchSignals"])
})

it("handles failed registration, hides private service errors and requires another decision after refresh", async () => {
  await mount()
  Companion.mockRejectedValueOnce(new Error("private credentials"))
  toggle().click()
  await settle()
  expect(toggle().hidden).toBe(true)
  expect(panel().textContent).not.toContain("private")
  expect(off).toHaveBeenCalledOnce()
  document.querySelector<HTMLButtonElement>("button")!.click()
  await settle()
  expect(order()).toEqual(["state", "signals", "watchSignals", "state", "signals"])
  expect(toggle().textContent).toBe("开始留意")
})

it("keeps the current subscription during an interaction but retires it on state failure", async () => {
  await mount()
  toggle().click()
  emit({ type: "ready" })
  emit({ type: "results", items: [sample] })
  await settle()
  Companion.mockResolvedValueOnce({ eventApplied: true })
  ;[...document.querySelectorAll("button")].find(b => b.textContent === "摸摸")!.click()
  await settle()
  expect(order()).toEqual(["state", "signals", "watchSignals", "interact", "state"])
  expect(panel().querySelector("li")).toBeTruthy()
  Companion.mockRejectedValueOnce(new Error("dsh/disconnected"))
  document.querySelector<HTMLButtonElement>("button")!.click()
  await settle()
  expect(panel().hidden).toBe(true)
  expect(panel().querySelector("li")).toBeNull()
  expect(off).toHaveBeenCalledOnce()
  expect(order().at(-1)).toBe("stopSignals")
})

it("ignores a retired metadata probe", async () => {
  Companion.mockResolvedValueOnce(snapshot)
  const probe = pending()
  await mount()
  dispose?.()
  probe.resolve(available)
  await settle()
  expect(probe.cancel).toHaveBeenCalledOnce()
  expect(toggle()).toBeNull()
})
