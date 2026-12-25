// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { mobileEngine } from "./mobile"

const engine = vi.hoisted(() => vi.fn())
vi.mock("../api", () => ({ api: { mobileEngine: engine } }))

HTMLDialogElement.prototype.showModal = function () {
  this.open = true
}
HTMLDialogElement.prototype.close = function () {
  this.open = false
  this.dispatchEvent(new Event("close"))
}

const connectMobile = vi.fn()
const disconnect = vi.fn()
let dispose: void | (() => void)

beforeEach(() => {
  vi.useFakeTimers()
  engine.mockReset()
  connectMobile.mockReset()
  disconnect.mockReset()
})

afterEach(() => {
  dispose?.()
  document.body.replaceChildren()
  vi.useRealTimers()
})

async function mount(connectedMobile = false) {
  const root = document.createElement("section")
  document.body.append(root)
  dispose = mobileEngine.mount(root, {
    connected: true,
    connectedMobile,
    connectMobile,
    disconnect,
    open: vi.fn(),
    openSession: vi.fn(),
    usePrompt: vi.fn(),
    notify: vi.fn(),
    connectLocal: vi.fn(),
    connectSSH: vi.fn(),
    connect: vi.fn(),
    connectPair: vi.fn(),
    connectSaved: vi.fn(),
    connectedCloud: false,
    connectCloud: vi.fn(),
    cloudDisconnected: vi.fn(),
  })
  await vi.advanceTimersByTimeAsync(0)
  return root
}

async function click(label: string) {
  const target = Array.from(document.querySelectorAll("button")).find(b => b.textContent === label)
  expect(target, label).toBeDefined()
  target!.click()
  await vi.advanceTimersByTimeAsync(0)
}

it("手机引擎使用安装和启动进度，只在就绪后提供连接并展示实际运行方式", async () => {
  engine
    .mockResolvedValueOnce({ phase: "idle", current: false })
    .mockResolvedValueOnce({ phase: "installing", progress: 45 })
    .mockResolvedValueOnce({ phase: "idle", current: true, direct: true })
    .mockResolvedValueOnce({ phase: "starting" })
    .mockResolvedValueOnce({ phase: "ready", method: "proot" })
  const root = await mount()
  await click("安装内置运行时")
  expect(engine).toHaveBeenLastCalledWith("install")
  expect(root.querySelector("progress")!.value).toBe(45)
  await vi.advanceTimersByTimeAsync(700)
  await click("直启")
  expect(engine).toHaveBeenLastCalledWith("direct")
  expect(root.textContent).not.toContain("连接本机")
  await vi.advanceTimersByTimeAsync(700)
  expect(root.textContent).toContain("启动方式 · PRoot")
  await click("连接本机")
  expect(connectMobile).toHaveBeenCalledTimes(1)
})

it.each([
  [true, "", 1],
  [false, "", 0],
  [true, "mobile/exited", 0],
] as const)("停止后根据真实退出状态和当前连接断开手机会话（本机 %s，错误 %s）", async (mobile, error, count) => {
  engine
    .mockResolvedValueOnce({ phase: "ready", method: "direct" })
    .mockResolvedValueOnce({ phase: "stopping" })
    .mockResolvedValueOnce({ phase: "idle", current: true, error })
  await mount(mobile)
  await click("停止引擎")
  expect(engine).toHaveBeenCalledTimes(1)
  await click("确定")
  expect(engine).toHaveBeenLastCalledWith("stop")
  expect(disconnect).not.toHaveBeenCalled()
  await vi.advanceTimersByTimeAsync(700)
  expect(disconnect).toHaveBeenCalledTimes(count)
})

it("缺少运行时不提供启动按钮，离开页面后取消轮询", async () => {
  engine
    .mockResolvedValueOnce({ phase: "checking" })
    .mockResolvedValueOnce({ phase: "missing", error: "mobile/missing-asset" })
  const root = await mount()
  await vi.advanceTimersByTimeAsync(700)
  expect(root.textContent).toContain("缺少运行时")
  expect(root.querySelector("button")).toBeNull()
  dispose?.()
  await vi.advanceTimersByTimeAsync(5000)
  expect(engine).toHaveBeenCalledTimes(2)
})

it("iOS 只提供 NodeMobile 启动和前后台提示", async () => {
  const status = { method: "ios-embedded", current: true }
  engine
    .mockResolvedValueOnce({ ...status, phase: "idle", error: "mobile/start" })
    .mockResolvedValueOnce({ ...status, phase: "starting" })
    .mockResolvedValueOnce({ ...status, phase: "ready" })
  const root = await mount()
  expect(root.textContent).not.toMatch(/PRoot|直启|前台服务/)
  expect(root.textContent).toContain("无法启动 NodeMobile")
  expect(root.textContent).toContain("后台暂停")
  await click("启动 NodeMobile")
  expect(engine).toHaveBeenLastCalledWith("start")
  await vi.advanceTimersByTimeAsync(700)
  expect(root.textContent).toContain("启动方式 · NodeMobile")
  expect(root.textContent).not.toContain("前台系统操作")
  await click("连接本机")
  expect(connectMobile).toHaveBeenCalledOnce()
})

it("仅在原生支持时显示前台操作，并按原生授权结果更新", async () => {
  const status = { phase: "ready", method: "direct" }
  for (const phone of ["off", "confirming", "ready", "pending", "off"]) {
    engine.mockResolvedValueOnce({ ...status, phone })
  }
  const root = await mount()
  expect(root.textContent).toContain("地图搜索")
  expect(root.textContent).toContain("每次操作须在手机上确认")
  await click("申请启用")
  expect(engine).toHaveBeenLastCalledWith("phone-enable")
  expect(root.textContent).toContain("等待手机确认")
  await vi.advanceTimersByTimeAsync(3000)
  expect(root.textContent).toContain("已启用")
  await vi.advanceTimersByTimeAsync(3000)
  expect(root.textContent).toContain("等待手机确认")
  await click("撤销授权")
  expect(engine).toHaveBeenLastCalledWith("phone-stop")
  expect(root.textContent).toContain("申请启用")
})

it("鸿蒙引擎等待安装完成后才可启动，主动停止后要求重新打开应用", async () => {
  const status = { method: "ohos-embedded", current: true }
  let finish!: (value: unknown) => void
  const pending = new Promise(resolve => {
    finish = resolve
  })
  engine
    .mockResolvedValueOnce({ ...status, current: false, phase: "idle" })
    .mockReturnValueOnce(pending)
    .mockResolvedValueOnce({ ...status, phase: "ready" })
    .mockResolvedValueOnce({ ...status, phase: "restart" })
  const root = await mount()
  await click("安装内置运行时")
  expect(root.querySelector("progress")).toBeTruthy()
  expect(root.querySelector("button")).toBeNull()
  finish({ ...status, phase: "idle" })
  await vi.advanceTimersByTimeAsync(0)
  await click("启动鸿蒙引擎")
  expect(root.textContent).toContain("鸿蒙内置 Node.js")
  expect(root.textContent).not.toMatch(/PRoot|NodeMobile|前台服务/)
  await click("停止引擎")
  await click("确定")
  expect(root.textContent).toContain("请重新打开应用")
  expect(root.querySelector("button")).toBeNull()
})

it("鸿蒙停机失败保留连接，确认进程不能重启后才断开", async () => {
  const status = { method: "ohos-embedded", current: true, phase: "ready" }
  engine
    .mockResolvedValueOnce(status)
    .mockResolvedValueOnce({ ...status, error: "mobile/ohos-stop" })
    .mockResolvedValueOnce({ ...status, phase: "stopping" })
    .mockResolvedValueOnce({ ...status, phase: "restart" })
  const root = await mount(true)
  await click("停止引擎")
  await click("确定")
  expect(root.textContent).toContain("未能确认鸿蒙引擎已停止")
  expect(disconnect).not.toHaveBeenCalled()
  await click("停止引擎")
  await click("确定")
  await vi.advanceTimersByTimeAsync(700)
  expect(disconnect).toHaveBeenCalledOnce()
})
