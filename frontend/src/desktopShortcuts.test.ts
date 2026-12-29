// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import type { Tool, ToolContext } from "./shell"
import { desktopSettings } from "./tools/desktopSettings"

const native = vi.hoisted(() => ({
  DesktopClientVersion: vi.fn(),
  VerifyDesktopPackage: vi.fn(),
  DesktopAutostart: vi.fn(),
  DesktopCloseToTray: vi.fn(),
  SetDesktopAutostart: vi.fn(),
  SetDesktopCloseToTray: vi.fn(),
}))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => native)
vi.mock("./api", () => ({ api: {} }))

beforeEach(() => {
  vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener: vi.fn() }))
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
  native.DesktopAutostart.mockResolvedValue({ supported: true, on: false })
  native.DesktopCloseToTray.mockResolvedValue(true)
  native.DesktopClientVersion.mockResolvedValue({ version: "2.3.3", platform: "linux", arch: "amd64", supported: true })
})

afterEach(() => {
  document.body.replaceChildren()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
  vi.clearAllMocks()
})

const context = { connected: false } as ToolContext
const dialog = () => document.querySelector<HTMLDialogElement>("dialog[open]")
const ctrl = { ctrlKey: true }
const meta = { metaKey: true }
function press(modifier: KeyboardEventInit, key = ",", target: EventTarget = document) {
  const e = new KeyboardEvent("keydown", { key, bubbles: true, cancelable: true, ...modifier })
  target.dispatchEvent(e)
  return e.defaultPrevented
}

async function mount(platform: string, settings: Tool = desktopSettings, mobile = false) {
  vi.spyOn(navigator, "platform", "get").mockReturnValue(platform)
  vi.resetModules()
  const { Navigation } = await import("./navigation")
  const open = vi.fn()
  const nav = new Navigation([settings], document.createElement("aside"), open, open, open, mobile)
  const editor = document.createElement("textarea")
  editor.value = "unsaved"
  document.body.append(nav.sidebar, nav.header, editor)
  nav.select("chat", context)
  return { nav, editor, open }
}

it.each(["Linux x86_64", "Win32", "MacIntel"])("shows the right shortcut and overlays settings on %s", async platform => {
  const { nav, editor, open } = await mount(platform)
  const mac = platform === "MacIntel"
  const mod = mac ? meta : ctrl
  press(mod, "/")
  expect(dialog()?.textContent).toContain("桌面设置" + (mac ? "⌘" : "Ctrl") + " + ,")
  press(mod)
  expect(native.DesktopAutostart).not.toHaveBeenCalled()
  dialog()!.close()

  expect(press(mac ? ctrl : meta)).toBe(false)
  expect(press(mod, ",", editor)).toBe(true)
  expect(dialog()!.querySelector(".desktop-autostart")).not.toBeNull()
  expect(dialog()!.querySelector(".desktop-close-to-tray")).not.toBeNull()
  for (const key of [",", "p", "1", "n"]) press(mod, key)
  expect(document.querySelectorAll("dialog[open]")).toHaveLength(1)
  expect(native.DesktopAutostart).toHaveBeenCalledTimes(1)
  expect(native.DesktopCloseToTray).toHaveBeenCalledTimes(1)
  expect(native.SetDesktopAutostart).not.toHaveBeenCalled()
  expect(native.SetDesktopCloseToTray).not.toHaveBeenCalled()
  dialog()!.querySelector<HTMLButtonElement>("header button")!.click()
  expect(dialog()).toBeNull()
  expect(open).not.toHaveBeenCalled()
  expect(editor.isConnected).toBe(true)
  expect(editor.value).toBe("unsaved")
  nav.destroy()
})

it("leaves composition, prior handlers, disabled navigation and the full settings page alone", async () => {
  const { nav, editor } = await mount("Linux")
  const ignore = [{ isComposing: true }, { keyCode: 229 }, { repeat: true }, meta, { altKey: true }, { shiftKey: true }]
  for (const extra of ignore) press({ ...ctrl, ...extra })
  editor.addEventListener("keydown", event => event.preventDefault(), { once: true })
  press(ctrl, ",", editor)
  nav.sidebar.setAttribute("inert", "")
  press(ctrl)
  nav.sidebar.removeAttribute("inert")
  nav.select("desktop-settings", context)
  press(ctrl)
  expect(dialog()).toBeNull()
  expect(native.DesktopAutostart).not.toHaveBeenCalled()
  nav.destroy()
})

it("disposes only the overlay when closing, leaving the page or replacing navigation", async () => {
  const listener = vi.fn()
  const { nav } = await mount("Win32", {
    ...desktopSettings,
    mount() {
      document.addEventListener("tool-update", listener)
      return () => document.removeEventListener("tool-update", listener)
    },
  })
  const update = () => document.dispatchEvent(new Event("tool-update"))
  for (const close of [() => dialog()!.close(), () => nav.select("chat", context), () => nav.destroy()]) {
    press(ctrl)
    update()
    close()
    update()
    expect(dialog()).toBeNull()
  }
  expect(listener).toHaveBeenCalledTimes(3)
  expect(press(ctrl)).toBe(false)
})

it("does not advertise or invoke desktop settings on mobile", async () => {
  const { nav } = await mount("iPhone", desktopSettings, true)
  expect(press(meta)).toBe(false)
  press(meta, "/")
  expect(dialog()?.textContent).not.toContain("桌面设置")
  dialog()!.close()
  nav.destroy()
})

it("changes the send key offline and reflects the persisted choice in the shortcut list", async () => {
  const { nav } = await mount("MacIntel")
  press(meta)
  const setting = () => dialog()!.querySelector<HTMLInputElement>(".desktop-enter-sends")!
  expect(setting().checked).toBe(true)
  setting().click()
  dialog()!.close()
  press(meta)
  expect(setting().checked).toBe(false)
  dialog()!.close()
  press(meta, "/")
  expect(dialog()?.textContent).toContain("发送⌘ + Enter")
  expect(dialog()?.textContent).toContain("换行Enter")
  expect(dialog()?.textContent).toContain("在输入框中停止生成500 毫秒内连按两次 Esc")
  dialog()!.close()
  press(meta)
  setting().click()
  dialog()!.close()
  expect(native.SetDesktopAutostart).not.toHaveBeenCalled()
  expect(native.SetDesktopCloseToTray).not.toHaveBeenCalled()
  nav.destroy()
})
