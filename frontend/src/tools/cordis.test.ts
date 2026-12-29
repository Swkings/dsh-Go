// @vitest-environment jsdom
import { afterEach, beforeAll, beforeEach, expect, it, vi } from "vitest"
import { applyLanguage } from "../i18n"
import type { ToolContext } from "../shell"
import { plugins } from "./extensions"

const wire = vi.hoisted(() => ({
  CordisInventory: vi.fn(),
  StopCordisPlugin: vi.fn(),
  RemoveCordisPlugin: vi.fn(),
  ReadHostPlugins: vi.fn(),
}))
const api = vi.hoisted(() => ({ promptConnection: vi.fn(), sessions: vi.fn() }))
const subscribe = vi.hoisted(() => vi.fn())
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => wire)
vi.mock("../api", () => ({ api, subscribe }))

const clock = {
  name: "Clock", pluginId: "clock-1", agentId: "s1", purpose: "Display time", versions: 2,
  status: "running", running: true, host: true, client: true, revision: "first",
}
const idle = { ...clock, running: false, status: "idle", revision: "second" }
const root = document.createElement("div")
const stop = vi.fn()
const query = <T extends HTMLElement = HTMLButtonElement>(selector: string) => document.querySelector<T>(selector)!
const click = (selector: string) => query(selector).click()
const settle = () => new Promise<void>(resolve => setTimeout(resolve, 0))
const push = () => subscribe.mock.calls[0][2]()
let dispose: ReturnType<typeof plugins.mount>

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
  root.replaceChildren()
  document.body.replaceChildren(root)
  wire.ReadHostPlugins.mockResolvedValue({ items: [] })
  subscribe.mockReturnValue(stop)
  api.promptConnection.mockResolvedValue("host-1")
  api.sessions.mockResolvedValue([{ sessionId: "s1", title: "Make a clock" }])
  wire.CordisInventory.mockResolvedValue({ plugins: [clock] })
})
afterEach(async () => {
  dispose?.()
  document.body.replaceChildren()
  await applyLanguage("zh")
})

async function select(type: string) {
  const field = query<HTMLSelectElement>("select")
  field.value = type
  field.dispatchEvent(new Event("change"))
  await settle()
}
async function mount() {
  dispose = plugins.mount(root, { host: "Lab", sessionID: "s1" } as ToolContext)
  expect(wire.CordisInventory).not.toHaveBeenCalled()
  await select("cordis")
}

it("groups by owner, keeps approvals first, and filters the shown version without issuing calls", async () => {
  wire.CordisInventory.mockResolvedValue({
    plugins: [
      { ...idle, agentId: "s2", name: "Weather", pluginId: "other" },
      clock,
      { ...idle, name: "Build", pluginId: "build", status: "awaiting-approval" },
      { ...idle, name: "Upload", pluginId: "upload", status: "failed", failure: "host-load" },
    ],
  })
  await mount()
  expect([...root.querySelectorAll("h2,h3")].map(h => h.textContent)).toEqual([
    "当前对话", "Build", "Clock", "Upload", "其他对话", "Weather",
  ])
  for (const copy of ["Make a clock", "Display time", "2 个版本", "后台和界面", "待确认", "后台部分没能启动"])
    expect(root.textContent).toContain(copy)
  expect(query(".tool-card button").disabled).toBe(true)
  const search = query<HTMLInputElement>("input")
  search.value = "Clo"
  search.dispatchEvent(new Event("input"))
  expect(root.querySelectorAll(".tool-card")).toHaveLength(1)
  expect(root.querySelector("h2")).toBeNull()
  expect(wire.CordisInventory).toHaveBeenCalledExactlyOnceWith("host-1")
  expect(subscribe).toHaveBeenCalledWith("cordis", { connection: "host-1" }, expect.any(Function), expect.any(Function))
})

it("confirms each verb with the owner and uses the verified new revision after a stop", async () => {
  await mount()
  click(".tool-card button")
  expect(wire.StopCordisPlugin).not.toHaveBeenCalled()
  for (const copy of ["Lab", "clock-1", "s1", "保留全部版本", "所属对话的模型"])
    expect(query("dialog").textContent).toContain(copy)
  click("dialog .tool-row button")
  expect(wire.StopCordisPlugin).not.toHaveBeenCalled()
  wire.StopCordisPlugin.mockResolvedValue({ plugins: [idle], outcome: "stopped" })
  click(".tool-card button")
  click("dialog .danger")
  await settle()
  expect(wire.StopCordisPlugin).toHaveBeenCalledExactlyOnceWith("host-1", "first")
  expect(query(".tool-card button").disabled).toBe(true)
  expect(root.textContent).toContain("未运行")
  click(".tool-card .danger")
  expect(wire.RemoveCordisPlugin).not.toHaveBeenCalled()
  expect(query("dialog").textContent).toContain("删除全部版本")
  expect(query("dialog").textContent).toContain("2 个版本")
  wire.RemoveCordisPlugin.mockResolvedValue({ plugins: [], outcome: "removed" })
  click("dialog .danger")
  await settle()
  expect(wire.RemoveCordisPlugin).toHaveBeenCalledExactlyOnceWith("host-1", "second")
  expect(root.textContent).toContain("已移除")
  expect(root.textContent).toContain("还没有动态插件")
  expect(wire.ReadHostPlugins).not.toHaveBeenCalled()
})

it("invalidates an open confirmation on a revised inventory and blocks a replacement host", async () => {
  await mount()
  click(".tool-card .danger")
  await push()
  expect(query("dialog")).not.toBeNull()
  wire.CordisInventory.mockResolvedValueOnce({ plugins: [idle] })
  await push()
  expect(query("dialog")).toBeNull()
  expect(root.textContent).toContain("重新核对")
  click(".tool-card .danger")
  api.promptConnection.mockResolvedValue("host-2")
  click("dialog .danger")
  await settle()
  expect(root.textContent).toContain("重新打开")
  expect(query("dialog")).toBeNull()
  expect(query(".tool-card")).toBeNull()
  expect(wire.RemoveCordisPlugin).not.toHaveBeenCalled()
  expect(stop).toHaveBeenCalledOnce()
})

it("does not issue a late mutation after navigation or replace static plugins with a stale reply", async () => {
  await mount()
  let finish!: (value: string) => void
  api.promptConnection.mockReturnValueOnce(new Promise(resolve => (finish = resolve)))
  click(".tool-card button")
  click("dialog .danger")
  wire.ReadHostPlugins.mockResolvedValueOnce({ items: [{ id: "static", name: "Local", enabled: true }] })
  await select("plugin")
  expect(query("dialog")).toBeNull()
  finish("host-1")
  await settle()
  expect(wire.StopCordisPlugin).not.toHaveBeenCalled()
  expect(root.textContent).toContain("Local")
  expect(stop).toHaveBeenCalledOnce()
  let complete!: (value: unknown) => void
  wire.CordisInventory.mockReturnValueOnce(new Promise(resolve => (complete = resolve)))
  await select("cordis")
  await select("plugin")
  complete({ plugins: [clock] })
  await settle()
  expect(root.textContent).not.toContain("Clock")
  expect(subscribe.mock.calls.map(call => call[0])).toEqual(["cordis", "plugins", "plugins"])
})

it("coalesces invalidations during a write and does not replay a lost mutation", async () => {
  await mount()
  let reject!: (reason: Error) => void
  wire.RemoveCordisPlugin.mockReturnValueOnce(new Promise((_, fail) => (reject = fail)))
  click(".tool-card .danger")
  click("dialog .danger")
  await settle()
  await push()
  await push()
  reject(new Error("private diagnostics"))
  await settle()
  expect(root.textContent).not.toContain("private")
  expect(root.textContent).toContain("不要重复提交")
  expect(wire.CordisInventory).toHaveBeenCalledOnce()
  expect(wire.RemoveCordisPlugin).toHaveBeenCalledOnce()
  expect(query(".tool-card")).toBeNull()
  expect(stop).toHaveBeenCalledOnce()
})

it("never starts a watch or requests owner titles on an unsupported connection", async () => {
  await applyLanguage("en")
  wire.CordisInventory.mockRejectedValueOnce(new Error("cordis/unsupported"))
  await mount()
  expect(root.textContent).toContain("Connect directly")
  expect(api.sessions).not.toHaveBeenCalled()
  expect(subscribe).not.toHaveBeenCalled()
  expect(query(".tool-card")).toBeNull()
})
