// @vitest-environment jsdom
import { afterEach, beforeAll, beforeEach, expect, it, vi } from "vitest"
import type { ToolContext } from "../shell"
import { companion } from "./companion"

const service = vi.hoisted(() => ({ Companion: vi.fn(), ExportCompanion: vi.fn(), Live2D: vi.fn() }))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
const currentConnection = vi.hoisted(() => vi.fn())
vi.mock("../api", () => ({ api: { promptConnection: currentConnection } }))
vi.mock("@wailsio/runtime", () => ({ Events: { On: vi.fn() } }))

const hostTime = Date.UTC(2001, 0, 1)
const identity = { connection: "generation", storeId: "fixture" }
const changes = { ...identity, expectedRevision: 4 }
const snapshot = {
  ...identity,
  revision: 4,
  asOf: hostTime,
  state: {
    activity: "play",
    thought: "enjoy-play",
    activityUntil: hostTime + 3000,
    lastVisitAt: hostTime - 4000,
    lastInteractionAt: hostTime - 1000,
    energy: 0.92,
    valence: 0.5,
    closeness: 0.55,
  },
  capabilities: { memories: true, context: true, export: true },
}
const seed = {
  id: "known",
  kind: "fact",
  text: "Yellow tulips",
  keywords: ["Blue, green"],
  updatedAt: hostTime - 3000,
  source: { kind: "user-confirmed", sessionId: "session", messageId: "message" },
  pinned: true,
  expiresAt: hostTime + 5321,
}
const book = {
  storeId: "fixture",
  revision: 4,
  memories: [{ ...seed, id: "old", pinned: false, text: "Old memory", expiresAt: hostTime - 1 }, seed],
}
let root: HTMLElement
let dispose: ReturnType<typeof companion.mount>
const dialog = () => document.querySelector("dialog")!
const control = (text: string) => [...document.querySelectorAll("button")].find(b => b.textContent === text)!
const click = (text: string) => control(text).click()
const calls = (operation: string) => service.Companion.mock.calls.filter(args => args[0] === operation)
const settle = () => vi.advanceTimersByTimeAsync(0)
const mount = async () => {
  dispose = companion.mount(root, { connected: true } as ToolContext)
  await settle()
}
function deferred() {
  let resolve!: (value: unknown) => void
  const request = Object.assign(new Promise(done => (resolve = done)), { cancel: vi.fn() })
  return { request, resolve }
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
  vi.resetAllMocks()
  vi.useFakeTimers()
  root = document.createElement("div")
  root.className = "tool-page"
  const notice = document.createElement("div")
  notice.id = "notice"
  document.body.replaceChildren(root, notice)
  service.Companion.mockImplementation(async op => {
    if (op === "state") return structuredClone(snapshot)
    if (op === "signals") return { available: false }
    if (op === "memories") return structuredClone(book)
    return { revision: 5, storeId: identity.storeId }
  })
})
afterEach(() => {
  dispose?.()
  vi.useRealTimers()
  vi.unstubAllEnvs()
  document.body.replaceChildren()
})

it("can open local chat when the connected host has no companion service", async () => {
  service.Companion.mockRejectedValueOnce(new Error("companion/unavailable"))
  await mount()
  service.Companion.mockResolvedValueOnce({
    revision: "",
    api: "anthropic-messages",
    baseURL: "https://api.deepseek.com/anthropic",
    model: "deepseek-flash",
    hasKey: false,
    lines: [],
    draft: "local only",
  })
  click("轻量对话")
  await settle()
  expect(calls("lightLoad")).toEqual([["lightLoad", null]])
  expect(dialog().querySelector("textarea")!.value).toBe("local only")
  expect(calls("lightSend")).toHaveLength(0)
  dispose?.()
  dispose = undefined
  expect(dialog()).toBeNull()
})

it("opens host tasks on the connected owner without reusing the memory store", async () => {
  await mount()
  await click("伙伴任务")
  await settle()
  expect(calls("taskCapabilities")).toEqual([["taskCapabilities", { connection: identity.connection }]])
  expect(currentConnection).not.toHaveBeenCalled()
})

it("opens the independent task store even when the memory store is corrupt", async () => {
  service.Companion.mockRejectedValueOnce(new Error("companion/corrupt-store"))
  await mount()
  currentConnection.mockResolvedValueOnce("host")
  service.Companion.mockResolvedValueOnce({
    durableAcceptance: true,
    hostStoreId: "jobs",
    kinds: [],
  }).mockResolvedValueOnce({ tasks: [] })
  click("伙伴任务")
  await settle()
  expect(calls("taskCapabilities")).toEqual([["taskCapabilities", { connection: "host" }]])
  expect(calls("tasks")).toEqual([["tasks", { connection: "host", hostStoreId: "jobs" }]])
  expect(calls("memories")).toHaveLength(0)
})

it("ignores a late task entry after leaving a failed memory view", async () => {
  service.Companion.mockRejectedValueOnce(new Error("companion/corrupt-store"))
  await mount()
  const owner = deferred()
  currentConnection.mockReturnValueOnce(owner.request)
  click("伙伴任务")
  dispose?.()
  dispose = undefined
  owner.resolve("other host")
  await settle()
  expect(calls("taskCapabilities")).toHaveLength(0)
  expect(dialog()).toBeNull()
})

it("ArkWeb reports a widget update failure without losing the host view or requesting a stage", async () => {
  vi.stubEnv("MODE", "ohos")
  service.Companion.mockResolvedValueOnce({ ...snapshot, widgetError: "companion/widget-failed" })
  await mount()
  expect(service.Live2D).not.toHaveBeenCalled()
  expect(root.querySelector(".live2d")).toBeNull()
  expect(root.querySelector(".tool-card [role=status]")?.textContent).toBe("桌面卡片未能更新。")
  expect(root.textContent).toContain("Yellow tulips")
  expect(calls("signals")).toEqual([["signals", { connection: identity.connection }]])
  click("导出 JSON")
  expect(service.ExportCompanion).not.toHaveBeenCalled()
  click("确定")
  await settle()
  expect(service.ExportCompanion).toHaveBeenCalledExactlyOnceWith(identity.connection, identity.storeId, 4)
  click("摸摸")
  await settle()
  expect(calls("interact")).toEqual([["interact", { ...changes, type: "pet" }]])
  expect(root.textContent).not.toContain("桌面卡片未能更新。")
  expect(service.Live2D).not.toHaveBeenCalled()
})

it("uses host time for countdown and expiration, and leaves expired entries visible in the book", async () => {
  await mount()
  expect(service.Companion.mock.calls).toEqual([
    ["state", null],
    ["signals", { connection: identity.connection }],
    ["memories", identity],
  ])
  expect(root.textContent).toContain("玩耍中 · 0:03")
  expect(root.textContent).toContain("一起玩真开心。")
  expect(root.textContent).toContain("上次探望")
  expect(root.textContent).toContain("上次互动")
  expect([...root.querySelectorAll(".memory-text")].map(node => node.textContent)).toEqual([
    "Yellow tulips",
    "Old memory",
  ])
  expect(root.textContent?.match(/已过期/g)).toHaveLength(1)
  await vi.advanceTimersByTimeAsync(6000)
  expect(root.textContent).toContain("休息中")
  expect(root.textContent).not.toContain("一起玩真开心。")
  expect(root.textContent?.match(/已过期/g)).toHaveLength(2)
  expect(calls("state")).toHaveLength(1)
  expect(calls("memories")).toHaveLength(1)
  dispose?.()
  expect(vi.getTimerCount()).toBe(0)
})

it("offers only host-advertised actions and handles throttled interactions without replay", async () => {
  service.Companion.mockResolvedValueOnce({ ...snapshot, capabilities: {} })
  await mount()
  expect(calls("state")).toHaveLength(1)
  expect(calls("watchSignals")).toHaveLength(0)
  for (const text of ["搜索", "清空记忆", "导出 JSON", "添加记忆"]) expect(control(text)).toBeUndefined()
  service.Companion.mockResolvedValueOnce({ ...snapshot, eventApplied: false })
  click("摸摸")
  await settle()
  expect(calls("interact")).toEqual([["interact", { ...changes, type: "pet" }]])
  expect(document.querySelector("#notice")!.textContent).toContain("30 秒")
})

it("keeps denied reads distinct from missing capabilities and allows manual refresh", async () => {
  service.Companion.mockRejectedValueOnce(new Error("companion/forbidden"))
  await mount()
  expect(root.textContent).toContain("主机拒绝访问伙伴数据。")
  expect(root.textContent).not.toContain("DSH Go Bridge")
  expect(control("添加记忆")).toBeUndefined()
  click("刷新")
  await settle()
  expect(root.textContent).toContain("Yellow tulips")
  expect(root.textContent).not.toContain("主机拒绝访问伙伴数据。")
})

it("queries only on submit, respects host order, and retires stale context without sending again", async () => {
  await mount()
  const q = root.querySelector<HTMLInputElement>("input[type=search]")!
  q.value = "tulips"
  q.dispatchEvent(new Event("input"))
  q.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", isComposing: true }))
  expect(calls("context")).toHaveLength(0)
  service.Companion.mockResolvedValueOnce({
    ...book,
    memories: [seed],
    truncated: true,
    nextExpiryAt: hostTime + 2000,
  })
  q.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter" }))
  await settle()
  expect(calls("context")).toEqual([["context", { ...identity, query: "tulips", limit: 12 }]])
  expect(root.textContent).toContain("仅显示部分结果")
  expect(root.textContent).not.toContain("Old memory")
  await vi.advanceTimersByTimeAsync(3000)
  expect(root.textContent).toContain("请重新检索")
  expect(root.textContent).not.toContain("Yellow tulips")
  expect(calls("context")).toHaveLength(1)
  click("清除搜索")
  expect(root.textContent).toContain("Old memory")
})

it("cancels superseded and detached queries and never renders their late replies", async () => {
  await mount()
  const q = root.querySelector<HTMLInputElement>("input[type=search]")!
  for (const leave of [false, true]) {
    const { request, resolve } = deferred()
    service.Companion.mockReturnValueOnce(request)
    q.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter" }))
    if (leave) dispose?.()
    else q.dispatchEvent(new Event("input"))
    expect(request.cancel).toHaveBeenCalledOnce()
    resolve({ ...book, memories: [{ ...seed, text: "stale" }] })
    await settle()
    expect(root.textContent).not.toContain("stale")
  }
})

it("rejects a different store or revision and counts Unicode scalars in the query", async () => {
  await mount()
  const q = root.querySelector<HTMLInputElement>("input[type=search]")!
  q.value = "🌷".repeat(257)
  click("搜索")
  await settle()
  expect(calls("context")).toHaveLength(0)
  q.value = "🌷".repeat(256)
  for (const foreign of [{ storeId: "other" }, { revision: 8 }]) {
    service.Companion.mockResolvedValueOnce({ ...book, ...foreign, memories: [{ ...seed, text: "stale" }] })
    click("搜索")
    await settle()
    expect(root.textContent).not.toContain("stale")
    expect(root.textContent).toContain("核对")
  }
  expect(calls("context")).toHaveLength(2)
})

it("editing other fields preserves provenance, a comma in a keyword and millisecond precision", async () => {
  await mount()
  click("编辑")
  const text = dialog().querySelector("textarea")!
  text.value = "Edited"
  click("保存")
  await settle()
  const { updatedAt, ...editable } = seed
  expect(calls("remember")).toEqual([["remember", { ...changes, memory: { ...editable, text: "Edited" } }]])
  expect(calls("state")).toHaveLength(2)
})

it("accepts a local expiration for new memories, allows removing it and validates scalar lengths", async () => {
  await mount()
  click("添加记忆")
  const text = dialog().querySelector("textarea")!
  const expiry = dialog().querySelector<HTMLInputElement>("input[type=datetime-local]")!
  expiry.value = "2031-04-06T15:00"
  text.value = "🌷".repeat(513)
  click("保存")
  expect(calls("remember")).toHaveLength(0)
  text.value = "🌷".repeat(512)
  click("保存")
  await settle()
  expect(calls("remember")[0][1]).toEqual({
    ...changes,
    memory: {
      id: expect.any(String),
      kind: "fact",
      pinned: false,
      keywords: [],
      text: text.value,
      source: { kind: "manual" },
      expiresAt: new Date(2031, 3, 6, 15).valueOf(),
    },
  })
  click("编辑")
  dialog().querySelector<HTMLInputElement>("input[type=datetime-local]")!.value = ""
  click("保存")
  await settle()
  expect(calls("remember")[1][1].memory.expiresAt).toBeNull()
})

it("retains a conflicting draft, shows the current version, and saves again only on a second decision", async () => {
  await mount()
  click("编辑")
  const input = dialog().querySelector("textarea")!
  input.value = "My draft"
  service.Companion.mockRejectedValueOnce(new Error("companion/conflict"))
  click("保存")
  await settle()
  expect(control("保存").disabled).toBe(true)
  expect(input.value).toBe("My draft")
  service.Companion.mockResolvedValueOnce({
    ...book,
    revision: 7,
    memories: [{ ...seed, text: "Updated elsewhere" }],
  })
  click("重新读取")
  await settle()
  expect(calls("memories").at(-1)).toEqual(["memories", identity])
  expect(calls("remember")).toHaveLength(1)
  expect(dialog().textContent).toContain("Updated elsewhere")
  expect(input.value).toBe("My draft")
  click("核对后保存")
  await settle()
  expect(calls("remember")[1][1]).toMatchObject({
    ...identity,
    expectedRevision: 7,
    memory: { id: seed.id, text: "My draft" },
  })
})

it("does not resurrect a deleted memory after an uncertain save", async () => {
  await mount()
  click("编辑")
  const input = dialog().querySelector("textarea")!
  input.value = "keep me"
  service.Companion.mockRejectedValueOnce(new Error("companion/request-failed"))
  click("保存")
  await settle()
  service.Companion.mockResolvedValueOnce({ ...book, revision: 8, memories: [] })
  click("重新读取")
  await settle()
  expect(dialog().textContent).toContain("不会重新创建")
  expect(input.value).toBe("keep me")
  expect(control("保存").disabled).toBe(true)
  expect(calls("remember")).toHaveLength(1)
})

it.each(["清空记忆", "删除"])("requires explicit consent before %s and sends the right revision", async text => {
  await mount()
  const clear = text === "清空记忆"
  const op = clear ? "clear" : "forget"
  click(text)
  if (clear) expect(dialog().textContent).toContain("全部 2 条")
  click("取消")
  await settle()
  expect(calls(op)).toHaveLength(0)
  click(text)
  click("确定")
  await settle()
  expect(calls(op)).toEqual([[op, clear ? changes : { ...changes, id: seed.id }]])
})

it.each([true, false])("warns about plaintext and reports export only when saved (%s)", async saved => {
  await mount()
  service.ExportCompanion.mockResolvedValue(saved)
  click("导出 JSON")
  expect(dialog().textContent).toContain("明文")
  expect(dialog().textContent).toContain("已过期")
  expect(service.ExportCompanion).not.toHaveBeenCalled()
  click("确定")
  await settle()
  expect(service.ExportCompanion).toHaveBeenCalledExactlyOnceWith(identity.connection, identity.storeId, 4)
  expect(document.querySelector("#notice")!.textContent).toBe(saved ? "伙伴数据已导出。" : "")
})

it.each(["添加记忆", "清空记忆", "导出 JSON"])(
  "invalidates a stale %s dialog and prevents later writes",
  async label => {
    await mount()
    click(label)
    if (label === "添加记忆") dialog().querySelector("textarea")!.value = "do not write"
    const stale = control(label === "添加记忆" ? "保存" : "确定")
    dispose?.()
    expect(dialog()).toBeNull()
    stale.click()
    await settle()
    expect(calls("remember")).toHaveLength(0)
    expect(calls("clear")).toHaveLength(0)
    expect(service.ExportCompanion).not.toHaveBeenCalled()
  },
)

const room = { id: "harbor", title: "Harbor", updatedAt: hostTime, running: false }

async function listRooms() {
  const openSession = vi.fn()
  dispose = companion.mount(root, { connected: true, openSession } as unknown as ToolContext)
  await settle()
  expect(calls("rooms")).toHaveLength(0)
  const query = deferred()
  service.Companion.mockReturnValueOnce(query.request)
  click("伙伴对话")
  expect(calls("rooms")).toEqual([["rooms", identity]])
  query.resolve({ rooms: [room] })
  await settle()
  return openSession
}

it("opens a host-confirmed companion room without sending or binding", async () => {
  const open = await listRooms()
  expect(dialog().textContent).toContain("主机记忆和工具")
  service.Companion.mockResolvedValueOnce({ sessionId: "harbor" })
  click("Harbor")
  await settle()
  expect(calls("openRoom")).toEqual([["openRoom", { ...identity, sessionId: "harbor" }]])
  expect(calls("createRoom")).toHaveLength(0)
  expect(open).toHaveBeenCalledExactlyOnceWith("harbor")
  expect(document.querySelector("dialog[open]")).toBeNull()
})

it("creates one room and ignores a late reply after leaving the companion", async () => {
  const open = await listRooms()
  const create = deferred()
  service.Companion.mockReturnValueOnce(create.request)
  click("新建对话")
  click("Harbor")
  expect(calls("createRoom")).toEqual([["createRoom", identity]])
  expect(calls("openRoom")).toHaveLength(0)
  dispose?.()
  dispose = undefined
  create.resolve({ sessionId: "later" })
  await settle()
  expect(open).not.toHaveBeenCalled()
})

it("returns to the regular chat after explicit creation", async () => {
  const open = await listRooms()
  service.Companion.mockResolvedValueOnce({ sessionId: "new" })
  click("新建对话")
  await settle()
  expect(open).toHaveBeenCalledExactlyOnceWith("new")
})

it.each([
  ["phone-bound", "原设备"],
  ["wrong-session", "重新打开列表"],
  ["store-changed", "主机或记忆库已更换"],
])("does not take over a %s room", async (code, label) => {
  const open = await listRooms()
  service.Companion.mockRejectedValueOnce(new Error("companion/" + code))
  click("Harbor")
  await settle()
  expect(dialog().textContent).toContain(label)
  expect(open).not.toHaveBeenCalled()
  expect(calls("createRoom")).toHaveLength(0)
})
