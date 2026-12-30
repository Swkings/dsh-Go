// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { FileClock } from "lucide"
import { readChatAlertPrefs, showChatAlertSettings } from "./chatAlertSettings"
import { applyLanguage, languages, tr } from "./i18n"
import { Navigation } from "./navigation"

const mobile = vi.hoisted(() => vi.fn())
const ios = vi.hoisted(() => vi.fn())
const permission = vi.hoisted(() => vi.fn())
vi.mock("@wailsio/runtime", () => ({ System: { IsMobile: mobile, IsIOS: ios } }))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({ ChatAlertPermission: permission }))

const defaults = { enabled: true, completed: true, failed: true, approval: true, question: true }
let events: AbortController
beforeEach(() => {
  events = new AbortController()
  permission.mockReset().mockResolvedValue("granted")
  mobile.mockReturnValue(true)
  ios.mockReturnValue(false)
  vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener: vi.fn() }))
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
})

afterEach(async () => {
  events.abort()
  for (const dialog of document.querySelectorAll("dialog")) dialog.close()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  vi.unstubAllEnvs()
  await applyLanguage("zh")
  localStorage.clear()
})

function settings(dialog = showChatAlertSettings()) {
  const [enabled, ...kinds] = dialog.querySelectorAll<HTMLButtonElement>('[role="switch"]')
  const [request, refresh] = dialog.querySelectorAll<HTMLButtonElement>(".actions button")
  const status = dialog.querySelector('[role="status"]')!
  return { dialog, enabled, kinds, request, refresh, status }
}

it("默认全开，总开关保留各类选择，保存后事件能读到新值", () => {
  const changed = vi.fn(readChatAlertPrefs)
  document.addEventListener("dsh:alert-prefs", changed, { signal: events.signal })
  expect(readChatAlertPrefs()).toEqual(defaults)
  const { enabled, kinds, dialog } = settings()
  expect(kinds.map(node => node.firstChild?.textContent)).toEqual(["一轮完成", "出错或被停下", "等你确认", "向你提问"])
  for (const [index, key] of ["completed", "failed", "approval", "question"].entries()) {
    kinds[index].click()
    expect(changed).toHaveLastReturnedWith({ ...defaults, [key]: false })
    kinds[index].click()
  }
  kinds[1].click()
  enabled.click()
  expect(changed).toHaveLastReturnedWith({ ...defaults, enabled: false, failed: false })
  expect(kinds.every(node => node.disabled)).toBe(true)
  dialog.close()
  const reopened = settings()
  expect(reopened.enabled.getAttribute("aria-checked")).toBe("false")
  reopened.kinds[1].click()
  expect(changed).toHaveBeenCalledTimes(10)
  reopened.enabled.click()
  expect(reopened.kinds.every(node => !node.disabled)).toBe(true)
  expect(reopened.kinds[1].getAttribute("aria-checked")).toBe("false")
  expect(readChatAlertPrefs()).toEqual({ ...defaults, failed: false })
  expect(permission.mock.calls).toEqual([[false], [false]])
})

it("写入失败或回读不符不会误报保存或派发事件", () => {
  const changed = vi.fn()
  document.addEventListener("dsh:alert-prefs", changed, { signal: events.signal })
  const { enabled, dialog } = settings()
  vi.spyOn(Storage.prototype, "setItem")
    .mockImplementationOnce(() => {
      throw Error("private")
    })
    .mockImplementationOnce(() => {})
  for (let i = 0; i < 2; i++) {
    enabled.click()
    expect(enabled.getAttribute("aria-checked")).toBe("true")
    expect(dialog.querySelector('[role="alert"]')?.textContent).toBe("无法确认通知设置已保存，请重试。")
    expect(changed).not.toHaveBeenCalled()
  }
  enabled.click()
  expect(dialog.querySelector('[role="alert"]')).toBeNull()
  expect(changed).toHaveBeenCalledOnce()
})

it("系统先恢复焦点再返回授权结果时，自动回读但不重复申请", async () => {
  vi.useFakeTimers()
  try {
    permission.mockResolvedValueOnce("denied").mockResolvedValueOnce("pending").mockResolvedValueOnce("pending")
    const { dialog, request, status } = settings()
    await vi.advanceTimersByTimeAsync(0)
    request.click()
    await vi.advanceTimersByTimeAsync(0)
    window.dispatchEvent(new Event("focus"))
    await vi.advanceTimersByTimeAsync(750)
    expect(status.textContent).toContain("已允许通知")
    expect(permission.mock.calls).toEqual([[false],[true],[false],[false]])
    permission.mockResolvedValueOnce("pending")
    window.dispatchEvent(new Event("focus"))
    await vi.advanceTimersByTimeAsync(0)
    dialog.close()
    await vi.advanceTimersByTimeAsync(1500)
    expect(permission).toHaveBeenCalledTimes(5)
  } finally {
    vi.useRealTimers()
  }
})

it("只在明确点击后申请，返回前台和手动刷新仅读取，退出对话框移除监听", async () => {
  permission.mockResolvedValueOnce("denied").mockResolvedValueOnce("pending").mockResolvedValueOnce("disabled")
  const { dialog, request, refresh, status } = settings()
  await vi.waitFor(() => expect(request.hidden).toBe(false))
  expect(permission.mock.calls).toEqual([[false]])
  expect(status.textContent).toContain("可能跳转到系统设置")
  request.click()
  request.click()
  await vi.waitFor(() => expect(refresh.disabled).toBe(false))
  expect(status.textContent).toContain("正在等待")
  expect(request.hidden).toBe(true)
  document.dispatchEvent(new Event("visibilitychange"))
  await vi.waitFor(() => expect(status.textContent).toContain("Android 设置"))
  expect(request.hidden).toBe(true)
  refresh.click()
  await vi.waitFor(() => expect(status.textContent).toBe("Android 已允许通知。"))
  dialog.close()
  document.dispatchEvent(new Event("visibilitychange"))
  window.dispatchEvent(new Event("focus"))
  expect(permission.mock.calls).toEqual([[false], [true], [false], [false]])
})

it("过期的权限查询不能覆盖新结果，读取失败不显示原生错误", async () => {
  let finish!: (status: string) => void
  permission
    .mockImplementationOnce(() => new Promise(resolve => (finish = resolve)))
    .mockResolvedValueOnce("unsupported")
    .mockRejectedValueOnce(Error("private"))
  const { status, request, refresh } = settings()
  window.dispatchEvent(new Event("focus"))
  await vi.waitFor(() => expect(status.textContent).toContain("不支持"))
  finish("denied")
  await Promise.resolve()
  expect(request.hidden).toBe(true)
  expect(status.textContent).toContain("不支持")
  refresh.click()
  await vi.waitFor(() => expect(status.textContent).toBe("无法确认通知权限，请刷新状态。"))
  expect(request.hidden).toBe(true)
})

function navigation() {
  const open = vi.fn()
  const tools = [{ id: "replay", group: tr("个性化"), icon: FileClock, label: "Replay", mount: vi.fn() }]
  const nav = new Navigation(tools, document.createElement("section"), open, vi.fn(), vi.fn(), true)
  const entry = () => {
    tools[0].group = tr("个性化")
    nav.allTools()
    return [...document.querySelectorAll<HTMLButtonElement>(".tool-grid button")].find(b => b.textContent === tr("对话通知"))
  }
  return { open, nav, entry }
}

it("桌面和鸿蒙不显示对话通知入口，也不查询权限", () => {
  const { nav, entry } = navigation()
  mobile.mockReturnValueOnce(false)
  expect(entry()).toBeUndefined()
  document.querySelector("dialog")!.close()
  vi.stubEnv("MODE", "ohos")
  expect(entry()).toBeUndefined()
  expect(permission).not.toHaveBeenCalled()
  nav.destroy()
})

it.each(["Android", "iOS"])("%s 六语离线入口显示本系统权限提示，切换页面时关闭", async platform => {
  const { open, nav, entry } = navigation()
  ios.mockReturnValue(platform === "iOS")
  const other = platform === "iOS" ? "Android" : "iOS"
  for (const code of Object.keys(languages)) {
    await applyLanguage(code)
    permission.mockClear().mockResolvedValueOnce("denied").mockResolvedValueOnce("pending").mockResolvedValueOnce("disabled")
    entry()!.click()
    const { dialog, kinds, status, refresh, request } = settings(document.querySelector(".chat-alert-settings")!)
    expect(dialog.getAttribute("aria-label")).toBe(tr("对话通知"))
    expect(kinds[2].textContent).toContain(tr("等你确认"))
    expect(kinds[3].textContent).toContain(tr("向你提问"))
    if (platform === "iOS") expect(dialog.querySelector(":scope > small")?.textContent).toContain("iOS")

    async function checkStatus() {
      await vi.waitFor(() => expect(refresh.disabled).toBe(false), { interval: 1 })
      expect(status.textContent).toContain(platform)
      expect(dialog.textContent).not.toContain(other)
    }
    await checkStatus()
    expect(request.hidden).toBe(false)
    request.click()
    await checkStatus()
    expect(request.hidden).toBe(true)
    window.dispatchEvent(new Event("focus"))
    await checkStatus()
    expect(request.hidden).toBe(true)
    refresh.click()
    await checkStatus()
    expect(status.textContent).toBe(tr("{0} 已允许通知。", platform))
    expect(permission.mock.calls).toEqual([[false], [true], [false], [false]])
    nav.select("chat")
    expect(dialog.open).toBe(false)
  }
  nav.destroy()
  expect(open).not.toHaveBeenCalled()
})
