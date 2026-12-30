// @vitest-environment jsdom
import { WorkspaceFeed } from "../workspaceFeed"
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { mobileEngine } from "./mobile"
import { MobileStop } from "./mobileStop"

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
let mobileStop: MobileStop | undefined

beforeEach(() => {
  vi.useFakeTimers()
  engine.mockReset()
  connectMobile.mockReset()
  disconnect.mockReset()
  mobileStop = undefined
})

afterEach(() => {
  dispose?.()
  document.body.replaceChildren()
  vi.useRealTimers()
})

async function mount(connectedMobile = false) {
  if (connectedMobile && !mobileStop) {
    const owner: MobileStop = new MobileStop(() => mobileStop === owner, disconnect)
    mobileStop = owner
  }
  const root = document.createElement("section")
  document.body.append(root)
  dispose = mobileEngine.mount(root, {
    workspaces: new WorkspaceFeed(vi.fn()),
    connected: true,
    connectedMobile,
    mobileStop,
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

it("确认后才启动安全模式，停止后可正常启动", async () => {
  const idle = { current: true, safeAvailable: true, phase: "idle" }
  engine
    .mockResolvedValueOnce(idle)
    .mockResolvedValueOnce({ ...idle, phase: "starting", safe: true })
    .mockResolvedValueOnce({ ...idle, phase: "ready", safe: true, method: "proot", phone: "unavailable" })
    .mockResolvedValueOnce(idle)
    .mockResolvedValueOnce({ ...idle, phase: "starting" })
  const root = await mount()
  await click("以安全模式启动")
  expect(document.querySelector("dialog[open]")!.textContent).toContain("引擎仍能访问原目录")
  await click("取消")
  expect(engine).toHaveBeenCalledTimes(1)
  await click("以安全模式启动")
  await click("确定")
  expect(engine).toHaveBeenLastCalledWith("safe")
  expect(root.textContent).toContain("本次启动使用安全模式")
  expect(root.textContent).not.toContain("连接本机")
  await vi.advanceTimersByTimeAsync(700)
  expect(root.textContent).toContain("启动方式 · PRoot")
  expect(root.textContent).toContain("本次启动使用安全模式")
  expect(root.textContent).not.toContain("前台系统操作")
  await click("停止引擎")
  await click("确定")
  expect(root.textContent).not.toContain("本次启动使用安全模式")
  await click("启动 PRoot")
  expect(engine).toHaveBeenLastCalledWith("start")
})

it.each([
  ["mobile/safe-unavailable", "无法准备安全模式"],
  ["mobile/safe-preflight", "原文件未移动"],
])("安全模式被拒绝时清晰提示且不重试普通启动 %s", async (error, label) => {
  const idle = { phase: "idle", current: true, safeAvailable: true }
  engine.mockResolvedValueOnce(idle).mockResolvedValueOnce({ ...idle, error })
  const root = await mount()
  await click("以安全模式启动")
  await click("确定")
  await vi.advanceTimersByTimeAsync(3000)
  expect(root.textContent).toContain(label)
  expect(root.textContent).not.toContain("本次启动使用安全模式")
  expect(engine.mock.calls).toEqual([["status"], ["safe"]])
})

it("未声明恢复配置的旧引擎保持原有操作", async () => {
  engine.mockResolvedValueOnce({ phase: "idle", current: true })
  const root = await mount()
  expect(root.textContent).not.toContain("安全模式")
})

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
  expect(root.textContent).toContain("检测到文件或系统不兼容时，会改用 PRoot 启动")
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

it.each([
  ["proot", "idle", "", 1],
  ["ios-embedded", "idle", "mobile/ios-memory", 0],
  ["ohos-embedded", "restart", "mobile/ohos-restart", 1],
] as const)("切页后仍按本机退出回执处理 %s", async (method, phase, error, count) => {
  engine.mockResolvedValueOnce({ phase: "ready", method })
  if (method === "ohos-embedded") engine.mockResolvedValueOnce({ permissionStatus: "unsupported" })
  engine.mockResolvedValueOnce({ phase: "stopping", method }).mockResolvedValueOnce({ phase, method, error })
  await mount(true)
  await click("停止引擎")
  await click("确定")
  dispose?.()
  expect(disconnect).not.toHaveBeenCalled()
  await vi.advanceTimersByTimeAsync(700)
  expect(engine).toHaveBeenLastCalledWith("status")
  expect(disconnect).toHaveBeenCalledTimes(count)
})

it("切换语言重建页面时沿用等待中的停止命令和退出检查", async () => {
  let finish!: (value: unknown) => void
  engine
    .mockResolvedValueOnce({ phase: "ready" })
    .mockReturnValueOnce(new Promise(resolve => (finish = resolve)))
    .mockResolvedValueOnce({ phase: "stopping" })
    .mockResolvedValueOnce({ phase: "idle" })
  const page = await mount(true)
  await click("停止引擎")
  await click("确定")
  dispose?.()
  page.remove()
  const next = await mount(true)
  expect(next.textContent).toContain("正在停止")
  expect(engine.mock.calls).toEqual([["status"], ["stop"]])
  finish({ phase: "stopping" })
  await vi.advanceTimersByTimeAsync(700)
  expect(disconnect).not.toHaveBeenCalled()
  await vi.advanceTimersByTimeAsync(700)
  expect(disconnect).toHaveBeenCalledOnce()
  expect(engine.mock.calls).toEqual([["status"], ["stop"], ["status"], ["status"]])
})

it.each(["stop", "status"])("换主机后迟到的 %s 回执不能影响下一次手机连接", async operation => {
  let finish!: (value: unknown) => void
  engine.mockResolvedValueOnce({ phase: "ready" })
  if (operation === "status") engine.mockResolvedValueOnce({ phase: "stopping" })
  engine.mockReturnValueOnce(new Promise(resolve => (finish = resolve)))
  const page = await mount(true)
  await click("停止引擎")
  await click("确定")
  await vi.advanceTimersByTimeAsync(700)
  expect(engine).toHaveBeenLastCalledWith(operation)
  dispose?.()
  page.remove()
  mobileStop = undefined
  engine.mockResolvedValueOnce({ phase: "ready" })
  const next = await mount(true)
  finish({ phase: "idle" })
  await vi.advanceTimersByTimeAsync(700)
  expect(next.textContent).toContain("连接本机")
  expect(disconnect).not.toHaveBeenCalled()
})

it("撤销停止或离开未确认的页面都不发送命令", async () => {
  engine.mockResolvedValue({ phase: "ready" })
  await mount(true)
  await click("停止引擎")
  await click("取消")
  await click("停止引擎")
  const old = document.querySelector<HTMLDialogElement>("dialog[open]")!
  dispose?.()
  old.querySelector<HTMLButtonElement>("button.danger")!.click()
  await vi.advanceTimersByTimeAsync(3000)
  expect(engine.mock.calls).toEqual([["status"]])
  expect(disconnect).not.toHaveBeenCalled()
})

it("等待退出期间切换到远端后不再轮询手机引擎", async () => {
  engine.mockResolvedValueOnce({ phase: "ready" }).mockResolvedValueOnce({ phase: "stopping" })
  await mount(true)
  await click("停止引擎")
  await click("确定")
  dispose?.()
  mobileStop = undefined
  await vi.advanceTimersByTimeAsync(3000)
  expect(engine.mock.calls).toEqual([["status"], ["stop"]])
  expect(disconnect).not.toHaveBeenCalled()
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
  expect(root.textContent).toContain("默认短信应用")
  expect(root.textContent).toContain("收件人留空，须由你手动发送")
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
    .mockResolvedValueOnce({ permissionStatus: "permission_required" })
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
    .mockResolvedValueOnce({ permissionStatus: "permission_required" })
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

const embedded = { phase: "idle", method: "ohos-embedded", current: true }
const eligible = {
  supported: true,
  permissionStatus: "eligible",
  taskEnabled: false,
  taskActive: false,
  cleanupPending: false,
  error: "",
}
const enabled = { ...eligible, taskEnabled: true }

it.each(["permission_required", "eligibility_required", "mode_unsupported", "unsupported"])(
  "未取得连续任务资格 %s 时只显示限制，已开偏好仍可关闭",
  async permissionStatus => {
    const denied = { ...eligible, permissionStatus }
    engine
      .mockResolvedValueOnce(embedded)
      .mockResolvedValueOnce({ ...denied, taskEnabled: true })
      .mockResolvedValue(denied)
    const root = await mount()
    expect(root.textContent).toContain("不支持系统连续任务")
    await click("停用")
    expect(engine.mock.calls.map(([action]) => action)).toEqual([
      "status",
      "background",
      "background-disable",
      "background",
    ])
    expect(root.querySelector('button:not([hidden])[aria-label*="连续任务保护"]')).toBeNull()
    expect(root.textContent).not.toContain("更新失败")
  },
)

it("开关以回读为准，返回前台时区分待命、实际运行和清理中", async () => {
  engine
    .mockResolvedValueOnce(embedded)
    .mockResolvedValueOnce(eligible)
    .mockResolvedValueOnce(enabled)
    .mockResolvedValueOnce(eligible)
    .mockResolvedValueOnce(enabled)
    .mockResolvedValueOnce(enabled)
    .mockResolvedValueOnce({ ...enabled, taskActive: true })
    .mockResolvedValueOnce(eligible)
    .mockResolvedValueOnce({ ...eligible, taskActive: true, cleanupPending: true })
  const root = await mount()
  await click("启用")
  expect(root.textContent).toContain("后台保护更新失败")
  expect(root.textContent).toContain("未启用")
  await click("启用")
  expect(root.textContent).toContain("按需申请")
  expect(root.textContent).not.toContain("保护正在运行")
  document.dispatchEvent(new Event("visibilitychange"))
  await vi.advanceTimersByTimeAsync(0)
  expect(root.textContent).toContain("保护正在运行")
  await click("停用")
  expect(root.textContent).toContain("正在收尾")
  expect(root.textContent).not.toMatch(/保护正在运行|更新失败|未启用/)
})

it("申请或存储失败也要重新读取，异常原文不出现在页面上", async () => {
  engine
    .mockResolvedValueOnce(embedded)
    .mockResolvedValueOnce(eligible)
    .mockRejectedValueOnce(new Error("native failure"))
    .mockResolvedValueOnce({ ...eligible, error: "mobile/ohos-background-storage" })
    .mockRejectedValueOnce(new Error("native failure"))
  const root = await mount()
  await click("启用")
  expect(engine).toHaveBeenLastCalledWith("background")
  expect(root.textContent).toContain("更新失败")
  await click("刷新状态")
  expect(root.textContent).toContain("后台保护暂不可用")
  expect(root.textContent).not.toContain("native failure")
  expect(root.querySelector('button:not([hidden])[aria-label*="连续任务保护"]')).toBeNull()
})

it("开关更新期间隔离点击和过期回执，销毁后不再回读", async () => {
  let complete!: (state: typeof enabled) => void
  engine
    .mockResolvedValueOnce(embedded)
    .mockResolvedValueOnce(eligible)
    .mockReturnValueOnce(new Promise(resolve => (complete = resolve)))
  await mount()
  await click("启用")
  await click("启用")
  await click("刷新状态")
  dispose?.()
  dispose = undefined
  complete(enabled)
  document.dispatchEvent(new Event("visibilitychange"))
  await vi.advanceTimersByTimeAsync(0)
  expect(engine.mock.calls.map(([action]) => action)).toEqual(["status", "background", "background-enable"])
})

it("停用偏好写入失败，即使内存已关也允许手动重试停用", async () => {
  const failed = { ...eligible, error: "mobile/ohos-background-storage" }
  engine
    .mockResolvedValueOnce(embedded)
    .mockResolvedValueOnce(enabled)
    .mockResolvedValueOnce(failed)
    .mockResolvedValueOnce(failed)
    .mockResolvedValue(eligible)
  const root = await mount()
  await click("停用")
  expect(root.textContent).toContain("更新失败")
  await click("停用")
  expect(engine.mock.calls.filter(([action]) => action === "background-disable")).toHaveLength(2)
  expect(root.textContent).not.toContain("更新失败")
  expect(root.textContent).toContain("未启用")
})

const ready = { phase: "ready", method: "proot", restartRevision: 7, safe: true }

it("只在确认后重启当前运行，保留安全模式，远端连接不受影响", async () => {
  engine
    .mockResolvedValueOnce(ready)
    .mockResolvedValueOnce({ phase: "stopping", safe: true })
    .mockResolvedValueOnce({ phase: "starting", safe: true })
    .mockResolvedValue({ ...ready, restartRevision: 8 })
  const root = await mount()
  await click("重启引擎")
  expect(document.querySelector("dialog[open]")!.textContent).toContain("手动重新连接")
  await click("取消")
  expect(engine.mock.calls).toEqual([["status"]])
  await click("重启引擎")
  await click("确定")
  expect(engine.mock.calls).toEqual([["status"], ["restart:7"]])
  expect(root.textContent).toContain("正在停止")
  expect(root.textContent).not.toContain("连接本机")
  await vi.advanceTimersByTimeAsync(700)
  expect(root.textContent).toContain("正在启动")
  expect(root.textContent).not.toContain("重启引擎")
  await vi.advanceTimersByTimeAsync(700)
  expect(root.textContent).toContain("本次启动使用安全模式")
  expect(root.textContent).toContain("连接本机")
  expect(disconnect).not.toHaveBeenCalled()
  expect(connectMobile).not.toHaveBeenCalled()
})

it("NodeMobile 仅在本机引擎接受重启后断开，不自动连接", async () => {
  engine
    .mockResolvedValueOnce({ phase: "ready", method: "ios-embedded", restartRevision: 12 })
    .mockResolvedValueOnce({ phase: "stopping" })
  await mount(true)
  await click("重启引擎")
  expect(disconnect).not.toHaveBeenCalled()
  await click("确定")
  expect(engine.mock.calls).toEqual([["status"], ["restart:12"]])
  expect(disconnect).toHaveBeenCalledOnce()
  expect(connectMobile).not.toHaveBeenCalled()
})

it.each([
  { phase: "ready", method: "ios-embedded" },
  { phase: "ready", method: "ohos-embedded", restartRevision: 1 },
  { phase: "ready", method: "direct", restartRevision: 1.2 },
  { phase: "starting", method: "proot", restartRevision: 1 },
])("不向旧版、鸿蒙或未就绪的引擎提供重启 %j", async state => {
  engine.mockResolvedValueOnce(state).mockResolvedValue(eligible)
  const root = await mount()
  expect(root.textContent).not.toContain("重启引擎")
})

it("换代和离开页面都让旧重启确认失效", async () => {
  engine.mockResolvedValueOnce(ready).mockResolvedValue({ ...ready, restartRevision: 8 })
  await mount(true)
  await click("重启引擎")
  const old = document.querySelector<HTMLDialogElement>("dialog[open]")!
  await vi.advanceTimersByTimeAsync(3000)
  expect(old.open).toBe(false)
  old.querySelector<HTMLButtonElement>("button.danger")!.click()
  await click("重启引擎")
  const current = document.querySelector<HTMLDialogElement>("dialog[open]")!
  dispose?.()
  dispose = undefined
  expect(current.open).toBe(false)
  current.querySelector<HTMLButtonElement>("button.danger")!.click()
  expect(engine.mock.calls).toEqual([["status"], ["status"]])
  expect(disconnect).not.toHaveBeenCalled()
})

it("原生拒绝过期重启后重新展示真实状态，不断开连接或发起后续启动", async () => {
  engine.mockResolvedValueOnce(ready).mockResolvedValue({
    phase: "stopping",
    error: "mobile/restart-stale",
  })
  const root = await mount(true)
  await click("重启引擎")
  await click("确定")
  expect(root.textContent).toContain("状态已变化")
  expect(engine.mock.calls).toEqual([["status"], ["restart:7"]])
  expect(disconnect).not.toHaveBeenCalled()
})

it("退出超时后不启动，显示手动恢复提示", async () => {
  engine
    .mockResolvedValueOnce(ready)
    .mockResolvedValueOnce({ phase: "stopping" })
    .mockResolvedValue({ phase: "idle", current: true, error: "mobile/restart-timeout" })
  const root = await mount()
  await click("重启引擎")
  await click("确定")
  await vi.advanceTimersByTimeAsync(3500)
  expect(root.textContent).toContain("已取消重启")
  expect(root.textContent).toContain("启动 PRoot")
  expect(engine.mock.calls).toEqual([["status"], ["restart:7"], ["status"]])
})

it("重启回执不明时要求重新检查，不显示原始错误或自动重试", async () => {
  engine.mockResolvedValueOnce(ready).mockRejectedValueOnce(new Error("private failure"))
  const root = await mount(true)
  await click("重启引擎")
  await click("确定")
  await vi.advanceTimersByTimeAsync(3500)
  expect(root.textContent).toContain("未能确认重启")
  expect(root.textContent).not.toContain("private failure")
  expect(engine.mock.calls).toEqual([["status"], ["restart:7"]])
  expect(disconnect).not.toHaveBeenCalled()
})

it("离开页面时关闭等待回执的确认框，迟到的受理结果不能断开新连接", async () => {
  let complete!: (value: { phase: string }) => void
  engine
    .mockResolvedValueOnce(ready)
    .mockReturnValueOnce(new Promise(resolve => (complete = resolve)))
  await mount(true)
  await click("重启引擎")
  await click("确定")
  await click("确定")
  expect(engine.mock.calls).toEqual([["status"], ["restart:7"]])
  dispose?.()
  dispose = undefined
  expect(document.querySelector("dialog[open]")).toBeNull()
  mobileStop = undefined
  complete({ phase: "stopping" })
  await vi.advanceTimersByTimeAsync(3500)
  expect(disconnect).not.toHaveBeenCalled()
  expect(engine).toHaveBeenCalledTimes(2)
})
