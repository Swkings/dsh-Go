// @vitest-environment jsdom
import { expect, it, vi } from "vitest"
import { watchChatAlerts } from "./chatAlerts"

const mobile = vi.hoisted(() => ({
  TakeChatAlertClick: vi.fn(async () => ""),
  ResolveChatAlert: vi.fn<(connection: string, key: string) => Promise<string>>(),
  SyncChatAlerts: vi.fn(async () => {}),
  CloseChatBanner: vi.fn(async () => {}),
}))
const events = vi.hoisted(() => new Map<string, (event: unknown) => void>())
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => mobile)
vi.mock("@wailsio/runtime", () => ({
  Events: { On: (name: string, listen: (event: unknown) => void) => events.set(name, listen) },
}))

const tick = () => new Promise(resolve => setTimeout(resolve, 0))
it("仅向已连接的主机同步前后台与偏好，旧通知不能打断用户切换", async () => {
  document.body.innerHTML = '<div id="notice"></div>'
  const openSession = vi.fn()
  const alerts = watchChatAlerts({
    viewed: () => "foreground",
    busy: () => false,
    inTool: () => false,
    cancelStartup: vi.fn(),
    openSession,
  })
  alerts.bind(Promise.resolve("first"))
  await tick()
  expect(mobile.SyncChatAlerts).toHaveBeenLastCalledWith(
    "first",
    true,
    "foreground",
    expect.objectContaining({ enabled: true }),
  )
  window.dispatchEvent(new Event("blur"))
  await tick()
  expect(mobile.SyncChatAlerts).toHaveBeenLastCalledWith("first", true, "foreground", expect.objectContaining({ inactive: true }))
  window.dispatchEvent(new Event("focus"))
  await tick()
  expect(mobile.SyncChatAlerts).toHaveBeenLastCalledWith("first", true, "foreground", expect.objectContaining({ inactive: false }))
  window.dispatchEvent(new Event("blur"))
  events.get("chat:alert")!({ data: { connection: "first", kind: "approval", key: "first-key" } })
  const panel = document.querySelector<HTMLElement>(".chat-alert")!
  expect(panel.hidden).toBe(false)
  const visibility = vi.spyOn(document, "hidden", "get").mockReturnValue(true)
  document.dispatchEvent(new Event("visibilitychange"))
  await tick()
  expect(mobile.SyncChatAlerts).toHaveBeenLastCalledWith(
    "first",
    false,
    "",
    expect.objectContaining({ enabled: true, inactive: false }),
  )
  expect(panel.hidden).toBe(true)
  let finish!: (value: string) => void
  mobile.ResolveChatAlert.mockReturnValueOnce(new Promise(done => (finish = done)))
  mobile.TakeChatAlertClick.mockResolvedValueOnce("first-key")
  await events.get("chat:alert-click")!({})
  expect(mobile.ResolveChatAlert).not.toHaveBeenCalled()
  visibility.mockReturnValue(false)
  document.dispatchEvent(new Event("visibilitychange"))
  await tick()
  expect(mobile.ResolveChatAlert).toHaveBeenCalledExactlyOnceWith("first", "first-key")
  alerts.bind(Promise.resolve("second"))
  finish("old")
  await tick()
  expect(openSession).not.toHaveBeenCalled()
  localStorage.setItem("dsh-go.chat-alerts.enabled", "false")
  document.dispatchEvent(new Event("dsh:alert-prefs"))
  await tick()
  expect(mobile.SyncChatAlerts).toHaveBeenLastCalledWith(
    "second",
    true,
    "foreground",
    expect.objectContaining({ enabled: false }),
  )
  mobile.TakeChatAlertClick.mockResolvedValueOnce("disabled")
  await events.get("chat:alert-click")!({})
  await tick()
  expect(mobile.ResolveChatAlert).toHaveBeenCalledOnce()
  visibility.mockRestore()
  localStorage.clear()
})
