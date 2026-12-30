// @vitest-environment jsdom
import { expect, it, vi } from "vitest"
import { watchChatAlerts } from "./chatAlerts"
import { tr } from "./i18n"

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
  document.dispatchEvent(new Event("dsh:alert-granted"))
  await tick()
  expect(mobile.SyncChatAlerts).toHaveBeenLastCalledWith("first", true, "foreground", expect.objectContaining({ refreshLive: true }))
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

it("优先展示待办，保留同级顺序，积压时只关闭最早的低优先级横幅", async () => {
  document.body.replaceChildren()
  const alerts = watchChatAlerts({
    viewed: () => "",
    busy: () => false,
    inTool: () => false,
    cancelStartup: vi.fn(),
    openSession: vi.fn(),
  })
  alerts.bind(Promise.resolve("one"))
  await tick()
  const panel = document.querySelector<HTMLElement>(".chat-alert")!
  const send = (kind: string, key: string) =>
    events.get("chat:alert")!({ data: { connection: "one", kind, key } })
  send("completed", "1")
  send("completed", "2")
  send("failed", "3")
  expect(panel.textContent).toContain(tr("回合失败"))
  send("question", "4")
  send("approval", "5")
  send("approval", "5")
  expect(panel.textContent).toContain(tr("向你提问"))
  expect(mobile.CloseChatBanner).toHaveBeenCalledExactlyOnceWith("one", "1")
  send("gone", "4")
  expect(panel.textContent).toContain(tr("等你确认"))
  send("gone", "5")
  expect(panel.textContent).toContain(tr("回合失败"))
  send("gone", "3")
  expect(panel.textContent).toContain(tr("一轮完成"))
  send("gone", "2")
  expect(panel.hidden).toBe(true)
})
