// @vitest-environment jsdom
import { afterEach, beforeAll, beforeEach, expect, it, vi } from "vitest"
import type { ToolContext } from "../shell"
import { mcp } from "./extensions"

const service = vi.hoisted(() => ({
  promptConnection: vi.fn(),
  mcpSettings: vi.fn(),
  createMCPServer: vi.fn(),
  setMCPServerEnabled: vi.fn(),
  removeMCPServer: vi.fn(),
  probeMCPServer: vi.fn(),
  restartMCPServer: vi.fn(),
}))
const subscribe = vi.hoisted(() => vi.fn())
vi.mock("../api", () => ({ api: service, subscribe }))

const empty = { revision: 5, writable: true, servers: [] }
const server = { name: "Harbor_1", origin: "https://server.invalid", enabled: false }
const initial = { revision: 6, writable: true, servers: [server] }
const active = { revision: 7, writable: true, servers: [{ ...server, enabled: true }] }
const live = { name: "System", configured: true, status: { state: "connected", toolCount: 4 } }
const root = document.createElement("div")
const stop = vi.fn()
const query = <T extends HTMLElement = HTMLButtonElement>(selector: string) => document.querySelector<T>(selector)!
const click = (selector: string) => query(selector).click()
const settle = () => new Promise<void>(resolve => setTimeout(resolve, 0))
const push = (...rows: unknown[]) => subscribe.mock.calls.at(-1)![2](rows)
let dispose: ReturnType<typeof mcp.mount>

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
  subscribe.mockReturnValue(stop)
  service.promptConnection.mockResolvedValue("23")
  root.replaceChildren()
  document.body.replaceChildren(root)
})
afterEach(() => {
  dispose?.()
  document.body.replaceChildren()
})

async function mount(state: unknown = initial) {
  service.mcpSettings.mockResolvedValue(state)
  dispose = mcp.mount(root, { host: "Lab" } as ToolContext)
  await settle()
}

it("creates a disabled route, then confirms enable and removal against each returned revision", async () => {
  await mount(empty)
  expect(service.mcpSettings).toHaveBeenCalledExactlyOnceWith("23")
  click(".mcp-add")
  const address = server.origin + "/private-endpoint"
  const url = query<HTMLInputElement>("dialog input[type=url]")
  query<HTMLInputElement>("dialog input[type=text]").value = server.name
  url.value = address
  expect(query("dialog").textContent).toContain("默认停用")
  service.createMCPServer.mockResolvedValue(initial)
  click(".mcp-create .primary")
  await settle()
  expect(service.createMCPServer).toHaveBeenCalledExactlyOnceWith("23", 5, server.name, address)
  expect(url.value).toBe("")
  expect(query(".mcp-server").textContent).toContain("已停用")
  expect(root.textContent).toContain(server.origin)
  expect(root.textContent).not.toContain(address)
  expect(service.probeMCPServer).not.toHaveBeenCalled()
  click(".mcp-enable")
  expect(query("dialog").textContent).toContain("主机权限")
  expect(query("dialog").textContent).toContain(server.origin)
  expect(service.setMCPServerEnabled).not.toHaveBeenCalled()
  service.setMCPServerEnabled.mockResolvedValueOnce(active).mockResolvedValueOnce({ ...initial, revision: 8 })
  click(".mcp-confirm .primary")
  await settle()
  expect(service.setMCPServerEnabled).toHaveBeenCalledExactlyOnceWith("23", 6, server.name, true)
  expect(query(".mcp-server").textContent).toContain("已启用")
  click(".mcp-disable")
  await settle()
  expect(service.setMCPServerEnabled).toHaveBeenLastCalledWith("23", 7, server.name, false)
  click(".mcp-remove")
  expect(service.removeMCPServer).not.toHaveBeenCalled()
  expect(query("dialog").textContent).toContain(server.name)
  service.removeMCPServer.mockResolvedValue({ ...empty, revision: 9 })
  click(".mcp-confirm .danger")
  await settle()
  expect(service.removeMCPServer).toHaveBeenCalledExactlyOnceWith("23", 8, server.name)
  expect(query(".mcp-server")).toBeNull()
  expect(query("[role=status]").textContent).toContain("已移除")
})

it("keeps malformed or credential-bearing addresses out of create requests", async () => {
  await mount(empty)
  click(".mcp-add")
  const name = query<HTMLInputElement>("dialog input[type=text]")
  const url = query<HTMLInputElement>("dialog input[type=url]")
  url.value = server.origin
  for (const value of ["", "invalid name", "x".repeat(33)]) {
    name.value = value
    click("dialog .primary")
    expect(query("dialog [role=alert]").textContent).toContain("名称")
  }
  name.value = "My_service"
  for (const address of [
    "file:///tmp/mcp",
    "https://user@server.invalid",
    server.origin + "?x=1",
    server.origin + "#fragment",
    server.origin + "/${credential}",
    server.origin + "/%24%7Bcredential%7D",
    server.origin + "/bad space",
  ]) {
    url.value = address
    click("dialog .primary")
    expect(query("dialog [role=alert]").textContent).toContain("HTTP")
  }
  await settle()
  expect(service.createMCPServer).not.toHaveBeenCalled()
  query<HTMLDialogElement>("dialog").close()
  expect(url.value).toBe("")
})

it("retains explicit probe and restart for configured live servers on read-only hosts", async () => {
  await mount({ ...initial, writable: false })
  expect(query(".mcp-settings button")).toBeNull()
  expect(subscribe).toHaveBeenCalledExactlyOnceWith(
    "mcpManager/watch",
    {},
    expect.any(Function),
    expect.any(Function),
  )
  const marker = crypto.randomUUID()
  push(
    { ...live, authorization: { authorizationUrl: marker }, status: { ...live.status, lastError: marker } },
    {
      name: "Removed",
      configured: false,
      status: { state: "failed", reason: marker, result: { closeConfirmed: false, cleanupFailed: true } },
    },
  )
  expect(document.querySelectorAll(".mcp-probe")).toHaveLength(1)
  expect(root.textContent).toContain("4 个工具")
  expect(root.textContent).toContain("未确认连接已释放")
  expect(root.textContent).toContain("清理失败")
  expect(root.textContent).not.toContain(marker)
  click(".mcp-probe")
  expect(query("dialog").textContent).toContain("启动服务器进程")
  expect(service.probeMCPServer).not.toHaveBeenCalled()
  service.probeMCPServer.mockResolvedValue({
    ok: true,
    durationMs: 9.7,
    toolNames: ["harbor"],
    truncated: true,
    closeConfirmed: false,
    cleanupFailed: true,
    cleanupError: marker,
  })
  push({ ...live, status: { state: "disabled" } })
  click(".mcp-confirm .primary")
  await settle()
  expect(service.probeMCPServer).toHaveBeenCalledExactlyOnceWith("23", live.name)
  const result = query<HTMLDialogElement>(".mcp-result")
  for (const detail of ["连接成功", "10 ms", "harbor", "部分结果", "未确认测试连接已释放", "未能清理"]) {
    expect(result.textContent).toContain(detail)
  }
  expect(result.textContent).not.toContain(marker)
  result.close()
  click(".mcp-restart")
  expect(query("dialog").textContent).toContain("主机权限")
  expect(service.restartMCPServer).not.toHaveBeenCalled()
  click(".mcp-confirm .primary")
  await settle()
  expect(service.restartMCPServer).toHaveBeenCalledExactlyOnceWith("23", live.name)
  expect(root.textContent).toContain("已接受重启请求")
})

it("does not grant a replacement service the previous instance's confirmation", async () => {
  await mount()
  push(live)
  click(".mcp-probe")
  push({ ...live, configured: false })
  push(live)
  click(".mcp-confirm .primary")
  await settle()
  expect(service.probeMCPServer).not.toHaveBeenCalled()
  expect(root.textContent).toContain("服务状态已改变")
})

it.each(["mcp/conflict", "mcp/unverified", "unknown failure"])(
  "requires a new snapshot after %s",
  async failure => {
    await mount(active)
    service.setMCPServerEnabled.mockRejectedValue(new Error(failure))
    click(".mcp-disable")
    click(".mcp-disable")
    await settle()
    expect(query(".mcp-settings [role=alert]").textContent).toContain("刷新")
    expect(root.textContent).not.toContain(failure)
    expect(query(".mcp-server")).toBeNull()
    const oldPush = subscribe.mock.calls[0][2]
    service.mcpSettings.mockResolvedValue(initial)
    click(".tool-row button")
    await settle()
    expect(stop).toHaveBeenCalledOnce()
    oldPush([live])
    expect(query(".mcp-runtime")).toBeNull()
    expect(query(".mcp-enable")).toBeTruthy()
    expect(service.setMCPServerEnabled).toHaveBeenCalledOnce()
  },
)

it.each([".mcp-enable", ".mcp-restart", ".mcp-probe"])("blocks %s on a changed host", async selector => {
  await mount()
  push(live)
  click(selector)
  service.promptConnection.mockResolvedValue("24")
  click("dialog .primary")
  await settle()
  expect(service.setMCPServerEnabled).not.toHaveBeenCalled()
  expect(service.restartMCPServer).not.toHaveBeenCalled()
  expect(service.probeMCPServer).not.toHaveBeenCalled()
  expect(query(".mcp-runtime")).toBeNull()
  expect(query(".mcp-server")).toBeNull()
  expect(query("dialog")).toBeNull()
  expect(root.textContent).toContain("重新打开")
  expect(stop).toHaveBeenCalledOnce()
})

it("isolates unavailable settings, watch errors and late probe results on disposal", async () => {
  const marker = crypto.randomUUID()
  service.mcpSettings.mockRejectedValueOnce(new Error(marker))
  await mount()
  expect(root.textContent).toContain("无法读取 MCP 配置")
  push(live)
  click(".mcp-probe")
  let finish!: (result: unknown) => void
  service.probeMCPServer.mockReturnValueOnce(new Promise(resolve => (finish = resolve)))
  click("dialog .primary")
  await settle()
  subscribe.mock.calls[0][3](marker)
  expect(root.textContent).toContain("无法读取 MCP 运行状态")
  expect(document.body.textContent).not.toContain(marker)
  dispose?.()
  dispose = undefined
  finish({ ok: true, toolNames: [marker], durationMs: 1, closeConfirmed: true })
  await settle()
  expect(stop).toHaveBeenCalledOnce()
  expect(query("dialog")).toBeNull()
  expect(document.body.textContent).not.toContain(marker)
})
