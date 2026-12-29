// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import type { ToolContext } from "../shell"
import { plugins } from "./extensions"

const service = vi.hoisted(() => ({ ReadHostPlugins: vi.fn(), SetHostPlugin: vi.fn() }))
const connection = vi.hoisted(() => vi.fn())
const subscribe = vi.hoisted(() => vi.fn())
vi.mock("../api", () => ({ api: { promptConnection: connection }, subscribe }))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)

const voice = { id: "voice", name: "voice", revision: "a", enabled: false }
const enabled = { ...voice, revision: "b", enabled: true }
const loader = { id: "include:first", name: "voice", revision: "loader", enabled: true, fiberPhase: "active" }
const root = document.createElement("div")
const stop = vi.fn()
const wait = () => new Promise(resolve => setTimeout(resolve, 0))
const query = <T extends HTMLElement = HTMLButtonElement>(selector: string) => document.querySelector<T>(selector)!
const click = (selector: string) => query(selector).click()
const confirm = () => click("dialog .danger")
let dispose: ReturnType<typeof plugins.mount>
beforeEach(() => {
  vi.resetAllMocks()
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
  connection.mockResolvedValue("1")
  subscribe.mockReturnValue(stop)
  service.ReadHostPlugins.mockResolvedValue({ items: [voice] })
  root.replaceChildren()
  document.body.replaceChildren(root)
})
afterEach(() => {
  dispose?.()
  document.body.replaceChildren()
  vi.useRealTimers()
})
async function open() {
  dispose = plugins.mount(root, { host: "Lab" } as ToolContext)
  await wait()
}

it("lets the host enable optional bundles and disable active ones without an installed flag", async () => {
  service.ReadHostPlugins.mockResolvedValueOnce({
    items: [
      voice,
      { name: "missing", id: "missing", readOnlyReason: "not-installed" },
      { ...enabled, name: "active", id: "active" },
      { name: "locked", id: "locked", readOnlyReason: "management-required" },
    ],
  })
  await open()
  const buttons = [...root.querySelectorAll(".tool-card")].map(card => card.querySelector("button"))
  expect(buttons.map(b => b?.textContent)).toEqual(["启用", undefined, "停用", undefined])
  expect(root.textContent).toContain("management-required")
  buttons[0]!.click()
  expect(query("dialog").textContent).toContain("Lab")
  expect(service.SetHostPlugin).not.toHaveBeenCalled()
  service.SetHostPlugin.mockResolvedValueOnce({ application: "applied", items: [enabled] })
  confirm()
  await wait()
  expect(query(".tool-card button").textContent).toBe("停用")
  expect(service.SetHostPlugin).toHaveBeenCalledExactlyOnceWith("1", true, "a", true)
  expect(service.ReadHostPlugins).toHaveBeenCalledExactlyOnceWith("1", true)
})

it.each([
  ["overridden", undefined, "更高优先级"],
  ["restart-required", "no-hmr", "主机需要重启"],
  ["failed", "incompatible-version", "未能应用"],
])("keeps the effective Loader state after %s", async (application, issue, message) => {
  await open()
  const type = query<HTMLSelectElement>("select")
  service.ReadHostPlugins.mockResolvedValueOnce({ items: [loader] })
  type.value = "plugin"
  type.dispatchEvent(new Event("change"))
  await wait()
  expect(stop).toHaveBeenCalledOnce()
  expect(service.ReadHostPlugins).toHaveBeenLastCalledWith("1", false)
  expect(root.textContent).toContain("active")
  click(".tool-card button")
  expect(query("dialog").textContent).toContain("include:first")
  service.SetHostPlugin.mockResolvedValueOnce({ application, issue, items: [loader] })
  confirm()
  await wait()
  expect(service.SetHostPlugin).toHaveBeenCalledExactlyOnceWith("1", false, "loader", false)
  expect(query(".tool-card button").textContent).toBe("停用")
  expect(root.textContent).toContain(message)
  if (issue) expect(root.textContent).toContain(issue)
})

it("debounces changes and invalidates only a stale confirmation", async () => {
  await open()
  vi.useFakeTimers()
  expect(subscribe).toHaveBeenCalledWith("plugins", { connection: "1" }, expect.any(Function), expect.any(Function))
  const changed = subscribe.mock.calls[0][2]
  click(".tool-card button")
  changed()
  changed()
  await vi.advanceTimersByTimeAsync(299)
  expect(service.ReadHostPlugins).toHaveBeenCalledOnce()
  await vi.advanceTimersByTimeAsync(1)
  expect(service.ReadHostPlugins).toHaveBeenCalledTimes(2)
  expect(query("dialog")).not.toBeNull()
  service.ReadHostPlugins.mockResolvedValueOnce({ items: [enabled] })
  changed()
  await vi.advanceTimersByTimeAsync(300)
  expect(query("dialog")).toBeNull()
  expect(root.textContent).toContain("重新核对")
  expect(service.SetHostPlugin).not.toHaveBeenCalled()
})

it("retains the last list read-only on refresh failure, then rechecks the connection before writing", async () => {
  await open()
  service.ReadHostPlugins.mockRejectedValueOnce(new Error("private detail"))
  click(".tool-row button")
  await wait()
  expect(root.textContent).not.toContain("private detail")
  expect(root.textContent).toContain("voice")
  expect(query(".tool-card button").disabled).toBe(true)
  click(".tool-row button")
  await wait()
  click(".tool-card button")
  connection.mockResolvedValue("2")
  confirm()
  await wait()
  expect(root.textContent).toContain("重新打开")
  expect(query(".tool-card")).toBeNull()
  expect(service.SetHostPlugin).not.toHaveBeenCalled()
  expect(stop).toHaveBeenCalledOnce()
})

it("does not repeat a mutation after losing its readback", async () => {
  await open()
  click(".tool-card button")
  service.SetHostPlugin.mockRejectedValueOnce(new Error("private detail"))
  confirm()
  await wait()
  expect(service.SetHostPlugin).toHaveBeenCalledOnce()
  expect(root.textContent).toContain("不要重复提交")
  expect(root.textContent).not.toContain("private detail")
  expect(query("dialog")).toBeNull()
  expect(query(".tool-card")).toBeNull()
})
