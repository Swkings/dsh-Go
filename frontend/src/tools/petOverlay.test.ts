// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import whale from "../../../app/assets/pets/deepy-whale/pack.json"
import girl from "../../../app/assets/pets/whale-girl/pack.json"
import { updatePet } from "../petMood"
import type { Entry } from "./workshopModel"
import { setPet } from "./workshopPet"

const { android, overlay } = vi.hoisted(() => ({ android: vi.fn(), overlay: vi.fn() }))
vi.mock("@wailsio/runtime", () => ({ System: { IsAndroid: android } }))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({ PetOverlay: overlay }))
vi.mock("../api", () => ({ api: {} }))

const off = { supported: true, enabled: false, showing: false, granted: false, issue: "" }
const ready = { ...off, granted: true }
const active = { ...ready, enabled: true }
const wait = (ms = 0) => vi.advanceTimersByTimeAsync(ms)
const calls = () => overlay.mock.calls.map(([action]) => action)
const panel = () => document.querySelector<HTMLElement>(".ws-overlay")!
const open = () => document.querySelector<HTMLButtonElement>(".ws-friend")!.click()
const close = () => document.querySelector("dialog")!.close()
function click(text: string) {
  const button = [...document.querySelectorAll<HTMLButtonElement>("dialog button")].find(
    b => b.textContent === text && !b.closest("[hidden]"),
  )
  expect(button, text).toBeDefined()
  button!.click()
}

function mount(pack: typeof whale | typeof girl = whale) {
  const assets = Object.fromEntries(
    Object.values(pack.animations).map(a => [a.sheet, "data:image/png;base64,aGVsbG8="]),
  )
  setPet({ entry: { id: pack.id, title: { zh: pack.name } } as Entry, manifest: pack, assets }, vi.fn())
}

let status = off
let reduced: EventTarget & { matches: boolean }
beforeEach(() => {
  vi.useFakeTimers()
  reduced = Object.assign(new EventTarget(), { matches: false })
  vi.stubGlobal("matchMedia", () => reduced)
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
  document.body.innerHTML = '<div id="notice"></div>'
  android.mockReturnValue(true)
  status = off
  overlay.mockImplementation(async action => {
    if (action === "enable") status = active
    if (action === "disable") status = ready
    return status
  })
})
afterEach(async () => {
  setPet(undefined, vi.fn())
  await wait()
  updatePet("idle", false, "reset")
  document.body.replaceChildren()
  localStorage.clear()
  vi.useRealTimers()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
  vi.resetAllMocks()
})

it("leaves non-Android pets inside the app without any overlay calls", async () => {
  android.mockReturnValue(false)
  mount()
  open()
  await wait()
  expect(panel()).toBeNull()
  click("小")
  updatePet("working", false)
  setPet(undefined, vi.fn())
  await wait()
  expect(overlay).not.toHaveBeenCalled()
})

it("checks on every open and return, never equating permission with opt-in", async () => {
  mount()
  await wait()
  expect(calls()).toEqual(["status"])
  open()
  expect(panel().hidden).toBe(true)
  await wait()
  expect(panel().textContent).toContain("显示在其他应用上层")
  expect(panel().textContent).toContain("前台服务会显示桌宠")
  expect(panel().textContent).toContain("也可从系统通知关闭")
  expect(panel().textContent).toContain("可查看目标对话和待处理请求")
  expect(panel().textContent).toContain("回复开头可能在其他应用上方显示 30 秒")
  click("打开悬浮窗设置")
  await wait()
  expect(calls()).toEqual(["status", "status", "settings"])
  const hidden = vi.spyOn(document, "hidden", "get").mockReturnValue(true)
  document.dispatchEvent(new Event("visibilitychange"))
  await wait()
  expect(calls()).toHaveLength(3)
  status = ready
  hidden.mockReturnValue(false)
  document.dispatchEvent(new Event("visibilitychange"))
  await wait()
  expect(calls().at(-1)).toBe("status")
  click("大")
  await wait()
  expect(calls()).not.toContain("sync")
  expect(calls()).not.toContain("enable")
  click("启用")
  click("启用")
  await wait()
  expect(overlay).toHaveBeenLastCalledWith("enable", 120, false, "idle")
  expect(calls().filter(action => action === "enable")).toHaveLength(1)
  expect(panel().textContent).toContain("已启用")
  expect(document.querySelector(".ws-friend")).not.toBeNull()
  close()
  window.dispatchEvent(new Event("focus"))
  await wait()
  expect(calls().at(-1)).toBe("enable")
  open()
  await wait()
  expect(calls().at(-1)).toBe("status")
  click("停用")
  await wait()
  expect(calls().at(-1)).toBe("disable")
  expect(panel().textContent).toContain("未启用")
  expect(Object.keys(localStorage)).toEqual(["dsh-go.pet.size"])
})

it("sends only the selected size, effective pause and the six displayed moods, and refreshes on pack change", async () => {
  status = active
  mount()
  await wait()
  expect(overlay).toHaveBeenLastCalledWith("sync", 86, false, "idle")
  open()
  await wait()
  click("小")
  await wait()
  expect(overlay).toHaveBeenLastCalledWith("sync", 60, false, "idle")
  reduced.matches = true
  reduced.dispatchEvent(new Event("change"))
  await wait()
  expect(overlay).toHaveBeenLastCalledWith("sync", 60, true, "idle")
  reduced.matches = false
  reduced.dispatchEvent(new Event("change"))
  await wait()
  expect(overlay).toHaveBeenLastCalledWith("sync", 60, false, "idle")
  click("暂停动作")
  await wait()
  expect(overlay).toHaveBeenLastCalledWith("sync", 60, true, "idle")
  for (const mood of ["thinking", "working"] as const) {
    updatePet(mood, false)
    await wait()
    expect(overlay).toHaveBeenLastCalledWith("sync", 60, true, mood)
  }
  mount(girl)
  await wait()
  expect(calls().slice(-2)).toEqual(["status", "sync"])
  expect(overlay).toHaveBeenLastCalledWith("sync", 60, true, "working")
  updatePet("idle", false, "done")
  await wait(1500)
  expect(overlay).toHaveBeenLastCalledWith("sync", 60, true, "attention")
  updatePet("idle", true)
  await wait()
  expect(overlay).toHaveBeenLastCalledWith("sync", 60, true, "notification")
  updatePet("idle", true, "failed")
  await wait()
  expect(overlay).toHaveBeenLastCalledWith("sync", 60, true, "error")
  setPet(undefined, vi.fn())
  await wait(6000)
  expect(calls().at(-1)).toBe("disable")
  expect(document.querySelector(".ws-friend")).toBeNull()
})

it("a notification stop reported by sync prevents further writes and never restarts the service", async () => {
  status = active
  mount()
  await wait()
  status = ready
  updatePet("working", false)
  await wait()
  expect(overlay).toHaveBeenLastCalledWith("sync", 86, false, "working")
  overlay.mockClear()
  updatePet("idle", false, "reset")
  await wait()
  expect(overlay).not.toHaveBeenCalled()
  open()
  await wait()
  expect(calls()).toEqual(["status"])
  expect(panel().textContent).toContain("未启用")
})

it("finishes removal after an outstanding enable and retires the old dialog", async () => {
  status = ready
  mount()
  open()
  await wait()
  let resolve!: (value: typeof active) => void
  overlay.mockImplementationOnce(() => new Promise(done => (resolve = done)))
  click("启用")
  await wait()
  setPet(undefined, vi.fn())
  expect(panel()).toBeNull()
  window.dispatchEvent(new Event("focus"))
  expect(calls().at(-1)).toBe("enable")
  resolve(active)
  await wait()
  expect(calls().slice(-2)).toEqual(["enable", "disable"])
})

it("keeps controls unavailable until Android returns supported status and uses only safe issue text", async () => {
  status = { ...off, supported: false }
  mount()
  open()
  await wait()
  expect(panel().hidden).toBe(true)
  close()
  overlay.mockRejectedValueOnce(new Error("private path"))
  open()
  await wait()
  expect(panel().textContent).not.toContain("private path")
  expect(panel().textContent).toContain("暂时无法使用")
  for (const [issue, message] of [
    ["window", "无法显示悬浮窗"],
    ["image", "无法加载桌宠动画"],
    ["service", "悬浮服务未能运行"],
    ["permission", "允许"],
  ]) {
    status = { ...off, issue }
    click("刷新状态")
    await wait()
    expect(panel().textContent).toContain(message)
  }
})

it("refreshes permission on return even when Android previously failed to open settings", async () => {
  mount()
  open()
  await wait()
  status = { ...off, issue: "unavailable" }
  click("打开悬浮窗设置")
  await wait()
  status = { ...ready, issue: "unavailable" }
  window.dispatchEvent(new Event("focus"))
  await wait()
  expect(calls().at(-1)).toBe("status")
  expect(calls()).not.toContain("enable")
  click("启用")
  await wait()
  expect(panel().textContent).toContain("已启用")
  expect(panel().textContent).not.toContain("暂时无法使用")
})

it("syncs the most recent mood once when a new pack is loading", async () => {
  let resolve!: (value: typeof active) => void
  overlay.mockImplementationOnce(() => new Promise(done => (resolve = done)))
  mount()
  await wait()
  updatePet("thinking", false)
  updatePet("working", false)
  resolve(active)
  await wait()
  expect(calls()).toEqual(["status", "sync"])
  expect(overlay).toHaveBeenLastCalledWith("sync", 86, false, "working")
})

it.each(["close", "hide", "replace", "remove"])("honours a stop queued behind sync on %s", async exit => {
  status = active
  mount()
  open()
  await wait()
  overlay.mockClear()
  let resolve!: (value: typeof active) => void
  overlay.mockImplementationOnce(() => new Promise(done => (resolve = done)))
  updatePet("working", false)
  await wait()
  click("停用")
  if (exit === "close") close()
  if (exit === "hide") {
    vi.spyOn(document, "hidden", "get").mockReturnValue(true)
    document.dispatchEvent(new Event("visibilitychange"))
  }
  if (exit === "replace") mount(girl)
  if (exit === "remove") setPet(undefined, vi.fn())
  resolve(active)
  await wait()
  updatePet("idle", false, "reset")
  await wait()
  expect(calls()).toEqual(exit === "replace" ? ["sync", "disable", "status"] : ["sync", "disable"])
  expect(status.enabled).toBe(false)
  if (exit === "hide") expect(panel().textContent).toContain("未启用")
})

it("checks the native stop result even when the pet is removed during the call", async () => {
  status = active
  mount()
  open()
  await wait()
  overlay.mockClear()
  let resolve!: (value: typeof active) => void
  overlay.mockImplementationOnce(() => new Promise(done => (resolve = done)))
  click("停用")
  await wait()
  setPet(undefined, vi.fn())
  resolve(active)
  await wait()
  expect(calls()).toEqual(["disable"])
  expect(document.getElementById("notice")!.textContent).toContain("长按桌宠并选择「停用桌宠」")
})

it("warns on a rejected stop after closing and permits an explicit retry", async () => {
  status = active
  mount()
  open()
  await wait()
  overlay.mockClear()
  overlay.mockRejectedValueOnce(new Error("private path"))
  click("停用")
  close()
  await wait()
  expect(document.getElementById("notice")!.textContent).toContain("长按桌宠并选择「停用桌宠」")
  open()
  await wait()
  click("停用")
  await wait()
  expect(calls()).toEqual(["disable", "status", "disable"])
  expect(panel().textContent).toContain("未启用")
})

it("still cancels enable if the dialog closes before dispatch", async () => {
  status = ready
  mount()
  open()
  await wait()
  overlay.mockClear()
  click("启用")
  close()
  await wait()
  expect(overlay).not.toHaveBeenCalled()
})
