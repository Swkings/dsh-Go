// @vitest-environment jsdom
import { afterEach, beforeEach, expect, test, vi } from "vitest"
import type { ToolContext } from "../shell"
import { bots } from "./bots"
import { logins } from "./logins"

const service = vi.hoisted(() => ({
  Bots: vi.fn(),
  ReadHostPlugins: vi.fn(),
  SetHostPlugin: vi.fn(),
  ChangeBot: vi.fn(),
  Logins: vi.fn(),
  LogoutDevice: vi.fn(),
}))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
const promptConnection = vi.hoisted(() => vi.fn())
vi.mock("../api", () => ({ api: { promptConnection }, subscribe: () => vi.fn() }))

const root = document.createElement("section")
const ctx = { openSession: vi.fn(), notify: vi.fn() } as unknown as ToolContext
let dispose: void | (() => void)
beforeEach(() => {
  document.body.append(root)
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.remove()
  }
  promptConnection.mockResolvedValue("host")
  service.ReadHostPlugins.mockResolvedValue({ items: [] })
})
afterEach(() => {
  if (dispose) dispose()
  root.replaceChildren()
  document.body.replaceChildren()
  vi.resetAllMocks()
})

function click(label: string) {
  const button = [...document.querySelectorAll("button")].find(item => item.textContent === label)
  if (!button) throw new Error("button unavailable: " + label)
  button.click()
}

const bot = { id: "bot", name: "Bird", sessionId: "session-2", working: true }
const team = { availability: "ready", boot: "boot", bots: [bot] }

test("a read-only team exposes no Bot mutation even with a working Bot", async () => {
  service.Bots.mockResolvedValue({ ...team, readOnly: true })
  dispose = bots.mount(root, ctx)
  await vi.waitFor(() => expect(root.textContent).toContain("只读"))
  expect(root.textContent).not.toMatch(/创建 Bot|停止当前回合|发送并打开|删除/)
  click("打开对话")
  expect(ctx.openSession).toHaveBeenCalledWith(bot.sessionId)
  expect(service.ChangeBot).not.toHaveBeenCalled()
})

test("stop targets the displayed boot and backing session, then reloads", async () => {
  service.Bots.mockResolvedValueOnce(team).mockResolvedValue({ ...team, bots: [{ ...bot, working: false }] })
  dispose = bots.mount(root, ctx)
  await vi.waitFor(() => expect(root.textContent).toContain("停止当前回合"))
  click("停止当前回合")
  await vi.waitFor(() => expect(service.Bots).toHaveBeenCalledTimes(2))
  expect(service.ChangeBot).toHaveBeenCalledWith({
    action: "stop",
    boot: "boot",
    id: bot.id,
    sessionId: bot.sessionId,
  })
  expect(root.textContent).not.toContain("停止当前回合")
})

test("a missing DS Bot route offers enable for an installed bundle after confirmation", async () => {
  service.Bots.mockResolvedValue({ availability: "missing" })
  const bundle = { id: "ds-bot", name: "ds-bot", installed: true, enabled: false, revision: "first" }
  service.ReadHostPlugins.mockResolvedValueOnce({ items: [bundle] })
  service.SetHostPlugin.mockResolvedValueOnce({ application: "applied", items: [{ ...bundle, enabled: true }] })
  dispose = bots.mount(root, ctx)
  await vi.waitFor(() => expect(root.textContent).toContain("启用插件"))
  click("启用插件")
  expect(service.SetHostPlugin).not.toHaveBeenCalled()
  expect(document.querySelector("dialog")!.textContent).toContain("所有设备")
  click("确定")
  await vi.waitFor(() => expect(service.Bots).toHaveBeenCalledTimes(2))
  expect(service.SetHostPlugin).toHaveBeenCalledExactlyOnceWith("host", true, "first", true)
  expect(ctx.notify).toHaveBeenCalledWith("已启用")
})

test("the Bot shortcut addresses a unique Loader entry and rejects a stale Host", async () => {
  const item = { id: "include:bot", name: "ds-bot", enabled: true, revision: "loader" }
  service.Bots.mockResolvedValue({ availability: "missing" })
  service.ReadHostPlugins.mockResolvedValueOnce({ items: [] }).mockResolvedValueOnce({ items: [item] })
  dispose = bots.mount(root, ctx)
  await vi.waitFor(() => expect(root.textContent).toContain("停用插件"))
  expect(service.ReadHostPlugins).toHaveBeenLastCalledWith("host", false)
  click("停用插件")
  expect(document.querySelector("dialog")!.textContent).toContain("include:bot")
  promptConnection.mockResolvedValue("other")
  click("确定")
  await vi.waitFor(() => expect(root.textContent).toContain("重新打开"))
  expect(service.SetHostPlugin).not.toHaveBeenCalled()
})

test("current device cannot be logged out, failed remote logout is never retried", async () => {
  service.Logins.mockResolvedValue({
    hostId: "host",
    pollIntervalMs: 60000,
    devices: [
      { id: "other", model: "Other", live: true },
      { id: "current", model: "This", current: true },
    ],
  })
  service.LogoutDevice.mockResolvedValue({ status: "failed", issuers: [{ issuer: "local", state: "partial" }] })
  dispose = logins.mount(root, ctx)
  await vi.waitFor(() => expect(root.textContent).toContain("本机"))
  expect(root.querySelector("h3")?.textContent).toBe("This")
  expect(root.querySelectorAll("button.danger")).toHaveLength(1)
  click("注销设备")
  expect(service.LogoutDevice).not.toHaveBeenCalled()
  click("确定")
  await vi.waitFor(() => expect(root.textContent).toContain("local · partial"))
  expect(service.LogoutDevice).toHaveBeenCalledExactlyOnceWith("host", "other")
  expect(service.Logins).toHaveBeenCalledTimes(2)
})
