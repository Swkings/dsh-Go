// @vitest-environment jsdom
import { afterEach, beforeEach, expect, test, vi } from "vitest"
import { applyLanguage } from "../i18n"
import type { ToolContext } from "../shell"
import { computer } from "./computer"

const { engine, agent } = vi.hoisted(() => ({ engine: vi.fn(), agent: vi.fn() }))
vi.mock("../api", () => ({ api: { engine }, agent }))

const dsh = { installed: true, running: true, managed: true, port: 9080 }
const service = { startedAt: 42, autostart: { supported: true, on: false } }
const ctx = { connected: true, host: "remote", disconnect: vi.fn(), connectLocal: vi.fn() }
let dispose: ReturnType<typeof computer.mount>

function mount(relabel = false) {
  dispose?.()
  const page = document.createElement("section")
  document.body.replaceChildren(page)
  dispose = computer.mount(page, ctx as unknown as ToolContext, relabel)
  return page
}

function click(label: string) {
  const button = [...document.querySelectorAll("button")].find(b => b.textContent === label)
  expect(button, label).toBeDefined()
  button!.click()
}

function checkbox() {
  return document.querySelector<HTMLInputElement>('input[type="checkbox"]')!
}

beforeEach(() => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
  engine.mockResolvedValue(dsh)
  agent.mockResolvedValue(service)
})

afterEach(async () => {
  dispose?.()
  dispose = undefined
  document.body.replaceChildren()
  vi.resetAllMocks()
  await applyLanguage("zh")
})

test("checks DSH first, shares a pending read across mounts and uses the host's login setting", async () => {
  let finish!: () => void
  engine.mockReturnValueOnce(new Promise(resolve => (finish = () => resolve(dsh))))
  const old = mount()
  const page = mount(true)
  expect(agent).not.toHaveBeenCalled()
  finish()
  await vi.waitFor(() => expect(checkbox()?.checked).toBe(false))
  expect(old.textContent).not.toContain("9080")
  expect(engine).toHaveBeenCalledExactlyOnceWith("")
  expect(agent).toHaveBeenCalledExactlyOnceWith("host-service")

  agent.mockResolvedValueOnce({ ...service, autostart: { supported: true, on: true, needsLogin: true } })
  checkbox().click()
  await vi.waitFor(() => expect(page.textContent).toContain("需要登录系统"))
  expect(agent).toHaveBeenLastCalledWith("host-autostart", { startedAt: 42, on: true })
  expect(checkbox().checked).toBe(true)
  checkbox().click()
  await vi.waitFor(() => expect(checkbox()?.checked).toBe(false))
  expect(agent).toHaveBeenLastCalledWith("host-autostart", { startedAt: 42, on: false })
  expect(page.textContent).not.toContain("需要登录系统")
  expect(engine).toHaveBeenCalledOnce()
})

test("stop is confirmed, blocks concurrent calls and stays stopped through language changes", async () => {
  const page = mount()
  await vi.waitFor(() => expect(page.textContent).toContain("9080"))
  click("停止主机")
  expect(document.querySelector("dialog")?.textContent).toMatch(
    /所有本机 Agent 会话.*托管的 DSH.*其他连接.*不会更改自动启动/,
  )
  click("取消")
  await Promise.resolve()
  expect(agent).toHaveBeenCalledOnce()

  let release!: () => void
  agent.mockReturnValueOnce(new Promise(resolve => (release = () => resolve({ stopped: true }))))
  const toggle = checkbox()
  click("停止主机")
  click("确定")
  expect(agent).toHaveBeenLastCalledWith("host-stop", { startedAt: 42 })
  toggle.click()
  expect(page.querySelector("button")).toBeNull()
  await applyLanguage("en")
  const waiting = mount(true)
  expect(waiting.querySelector("button")).toBeNull()
  release()
  await vi.waitFor(() => expect(waiting.textContent).toContain("The host has stopped"))
  await applyLanguage("zh")
  const stopped = mount(true)
  await vi.waitFor(() => expect(stopped.textContent).toContain("重新进入此页"))
  expect(stopped.textContent).not.toMatch(/9080|正在运行|刷新状态|配对设备/)
  expect(ctx.disconnect).not.toHaveBeenCalled()
  expect(engine).toHaveBeenCalledOnce()
  expect(agent).toHaveBeenCalledTimes(2)

  click("启动主机")
  await vi.waitFor(() => expect(stopped.textContent).toContain("9080"))
  expect(engine).toHaveBeenCalledTimes(2)
  expect(agent).toHaveBeenLastCalledWith("host-service")
})

test("an unsupported autostart setting still allows explicit stop and a new visit starts the host", async () => {
  agent.mockResolvedValueOnce({ ...service, autostart: { supported: false, on: false } })
  const page = mount()
  await vi.waitFor(() => expect(page.textContent).toContain("不支持自动启动"))
  expect(checkbox()).toBeNull()
  agent.mockResolvedValueOnce({ stopped: true })
  click("停止主机")
  click("确定")
  await vi.waitFor(() => expect(page.textContent).toContain("主机已停止"))
  const next = mount()
  await vi.waitFor(() => expect(next.textContent).toContain("9080"))
  expect(engine).toHaveBeenCalledTimes(2)
})

test.each([
  ["host-changed", "已更换或停止"],
  ["host-stop-timeout", "无法确认主机是否已停止"],
  ["host-autostart-unchanged", "系统未应用自动启动设置"],
])("does not restart or claim success after %s", async (code, message) => {
  const page = mount()
  await vi.waitFor(() => expect(checkbox()).not.toBeNull())
  agent.mockRejectedValueOnce(new Error(code))
  if (code === "host-autostart-unchanged") checkbox().click()
  else {
    click("停止主机")
    click("确定")
  }
  await vi.waitFor(() => expect(page.textContent).toContain(message))
  expect(page.textContent).toContain(code)
  expect(page.textContent).not.toMatch(/9080|重新进入此页/)
  expect(engine).toHaveBeenCalledOnce()
  expect(agent).toHaveBeenCalledTimes(2)
})

test("DSH stays manageable on a host-service error and a failed engine read never queries the host", async () => {
  engine.mockRejectedValueOnce(new Error("offline"))
  agent.mockRejectedValueOnce(new Error("host-invalid-response"))
  const page = mount()
  await vi.waitFor(() => expect(page.textContent).toContain("offline"))
  expect(agent).not.toHaveBeenCalled()
  click("重新检查")
  await vi.waitFor(() => expect(page.textContent).toContain("无效的响应"))
  expect(page.textContent).toContain("9080")
  expect(page.textContent).not.toContain("停止主机")
  click("停止")
  click("确定")
  await vi.waitFor(() => expect(checkbox()).not.toBeNull())
  expect(engine).toHaveBeenLastCalledWith("stop")
  expect(agent.mock.calls).toEqual([["host-service"], ["host-service"]])
})
