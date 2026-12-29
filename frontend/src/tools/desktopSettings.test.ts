// @vitest-environment jsdom
import { beforeEach, expect, it, vi } from "vitest"
import type { ToolContext } from "../shell"
import { desktopSettings } from "./desktopSettings"

const service = vi.hoisted(() => ({
  DesktopClientVersion: vi.fn(),
  VerifyDesktopPackage: vi.fn(),
  DesktopAutostart: vi.fn(),
  SetDesktopAutostart: vi.fn(),
  DesktopCloseToTray: vi.fn(),
  SetDesktopCloseToTray: vi.fn(),
}))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("../api", () => ({ api: {} }))

const root = document.createElement("section")
const check = () => root.querySelector<HTMLInputElement>(".desktop-autostart")!
const refresh = () => root.querySelector<HTMLButtonElement>("button")!
beforeEach(() => {
  vi.resetAllMocks()
  root.replaceChildren()
  document.body.replaceChildren(root)
  service.DesktopAutostart.mockResolvedValue({ supported: true, on: false })
  service.DesktopCloseToTray.mockResolvedValue(true)
  service.DesktopClientVersion.mockResolvedValue({ version: "2.3.3", platform: "linux", arch: "amd64", supported: true })
  desktopSettings.mount(root, {} as ToolContext)
})

it("waits for the native readback, then changes the client setting without a host", async () => {
  await vi.waitFor(() => expect(check().disabled).toBe(false))
  expect(service.SetDesktopAutostart).not.toHaveBeenCalled()
  service.SetDesktopAutostart.mockResolvedValueOnce({ supported: true, on: true })
  check().click()
  expect(check().disabled).toBe(true)
  expect(check().checked).toBe(false)
  await vi.waitFor(() => expect(check().checked).toBe(true))
  expect(service.SetDesktopAutostart).toHaveBeenCalledWith(true)
  service.SetDesktopAutostart.mockRejectedValueOnce(new Error("login-item/conflict"))
  check().click()
  await vi.waitFor(() => expect(root.textContent).toContain("属于其他安装"))
  expect(check().checked).toBe(true)
  expect(check().disabled).toBe(true)
  refresh().click()
  await vi.waitFor(() => expect(check().checked).toBe(false))
  expect(service.SetDesktopAutostart).toHaveBeenCalledTimes(2)
})

it("shows approval separately from enabled and lets a pending registration be withdrawn", async () => {
  service.DesktopAutostart.mockResolvedValueOnce({ supported: true, on: false, needsApproval: true })
  refresh().click()
  await vi.waitFor(() => expect(check().indeterminate).toBe(true))
  expect(root.textContent).toContain("批准 DSH Go")
  service.SetDesktopAutostart.mockResolvedValueOnce({ supported: true, on: false })
  check().click()
  expect(service.SetDesktopAutostart).toHaveBeenCalledWith(false)
  await vi.waitFor(() => expect(check().disabled).toBe(false))
  expect(check().checked || check().indeterminate).toBe(false)
})

it("makes no writes on an unbundled build or inaccessible registration", async () => {
  service.DesktopAutostart.mockResolvedValueOnce({ supported: false, on: false })
  refresh().click()
  await vi.waitFor(() => expect(root.textContent).toContain("已安装"))
  check().click()
  service.DesktopAutostart.mockRejectedValueOnce(new Error("private error"))
  refresh().click()
  await vi.waitFor(() => expect(root.textContent).toContain("检查系统权限"))
  expect(root.textContent).not.toContain("private error")
  expect(check().disabled).toBe(true)
  expect(service.SetDesktopAutostart).not.toHaveBeenCalled()
})

const tray = () => root.querySelector<HTMLInputElement>(".desktop-close-to-tray")!
it("only changes the tray setting after a successful write and readback", async () => {
  await vi.waitFor(() => expect(tray().checked).toBe(true))
  expect(service.SetDesktopCloseToTray).not.toHaveBeenCalled()
  service.SetDesktopCloseToTray.mockResolvedValueOnce(false)
  tray().click()
  expect(tray().checked).toBe(true)
  expect(tray().disabled).toBe(true)
  await vi.waitFor(() => expect(tray().checked).toBe(false))
  expect(service.SetDesktopCloseToTray).toHaveBeenCalledWith(false)
  service.SetDesktopCloseToTray.mockRejectedValueOnce(new Error("private path"))
  tray().click()
  await vi.waitFor(() => expect(root.textContent).toContain("配置目录的权限"))
  expect(root.textContent).not.toContain("private path")
  expect(tray().checked).toBe(false)
  expect(tray().disabled).toBe(true)
  root.querySelectorAll("button")[1].click()
  await vi.waitFor(() => expect(tray().checked).toBe(true))
  expect(service.SetDesktopAutostart).not.toHaveBeenCalled()
})

it("omits the tray switch on desktops without a registered tray", async () => {
  service.DesktopCloseToTray.mockResolvedValueOnce(null)
  root.replaceChildren()
  desktopSettings.mount(root, {} as ToolContext)
  await vi.waitFor(() => expect(root.textContent).toContain("没有可用托盘"))
  expect(tray()).toBeNull()
  expect(check().disabled).toBe(false)
  expect(service.SetDesktopCloseToTray).not.toHaveBeenCalled()
})

it("preserves the actual keyboard setting if local persistence fails", () => {
  const setting = root.querySelector<HTMLInputElement>(".desktop-enter-sends")!
  const save = vi.spyOn(Storage.prototype, "setItem").mockImplementationOnce(() => {
    throw new Error("private error")
  })
  try {
    expect(setting.checked).toBe(true)
    setting.click()
    expect(setting.checked).toBe(true)
    expect(root.textContent).toContain("无法保存键盘设置")
    expect(root.textContent).not.toContain("private error")
  } finally {
    save.mockRestore()
  }
})
