// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { applyLanguage, tr } from "../i18n"
import { mountAgentPresets } from "./agentPresets"

const host = vi.hoisted(() => vi.fn())
const api = vi.hoisted(() => ({
  ReadAgentPresets: vi.fn(),
  ReadAgentPreset: vi.fn(),
  SetDefaultAgentPreset: vi.fn(),
}))
vi.mock("../api", () => ({ api: { promptConnection: host } }))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => api)
const catalog = (active = "standard", revision = 3) => ({
  revision,
  writable: true,
  custom: active !== "standard",
  presets: ["standard", "minimal", "room", "broken"].map(id => ({
    id,
    name: id.toUpperCase(),
    description: "",
    isDefault: id === active,
    broken: id === "broken",
    internal: id === "room",
  })),
})
const q = (key: string) => document.querySelector<HTMLButtonElement>(key)!
const wait = () => new Promise(resolve => setTimeout(resolve, 0))
let dispose: (() => void) | undefined
async function open() {
  const root = document.createElement("div")
  document.body.append(root)
  dispose = mountAgentPresets(root, "Dock")
  await wait()
}
beforeEach(async () => {
  await applyLanguage("zh")
  vi.resetAllMocks()
  host.mockResolvedValue("host")
  api.ReadAgentPresets.mockResolvedValue(catalog())
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
})
afterEach(() => {
  dispose?.()
  document.body.replaceChildren()
})
it("confirms the visible preset and host, then renders the effective default after set and reset", async () => {
  await open()
  expect(document.querySelectorAll(".agent-preset-set")).toHaveLength(1)
  expect(q('[data-preset="broken"] button')).toBeNull()
  q(".agent-preset-set").click()
  expect(q(".agent-preset-confirm").textContent).toContain("Dock")
  expect(q(".agent-preset-confirm code").textContent).toBe("minimal")
  expect(api.SetDefaultAgentPreset).not.toHaveBeenCalled()
  api.SetDefaultAgentPreset.mockResolvedValueOnce(catalog("minimal", 4)).mockResolvedValueOnce(
    catalog("standard", 5),
  )
  q(".agent-preset-confirm .primary").click()
  await wait()
  expect(api.SetDefaultAgentPreset).toHaveBeenCalledWith("host", 3, "minimal", false)
  expect(q('[data-preset="minimal"] h3').textContent).toContain(tr(" · 默认"))
  q(".agent-presets-reset").click()
  q(".agent-preset-confirm .primary").click()
  await wait()
  expect(api.SetDefaultAgentPreset).toHaveBeenLastCalledWith("host", 4, "", true)
  expect(q(".agent-presets-reset")).toBeNull()
  expect(q('[data-preset="standard"] h3').textContent).toContain(tr(" · 默认"))
})
it("refuses an old form after a connection replacement", async () => {
  await open()
  q(".agent-preset-set").click()
  host.mockResolvedValue("new")
  q(".agent-preset-confirm .primary").click()
  await wait()
  expect(api.SetDefaultAgentPreset).not.toHaveBeenCalled()
  expect(q("[role=alert]").textContent).toContain(tr("主机连接已变更，请重新打开预设。"))
  expect(q(".agent-preset-set")).toBeNull()
})
it("keeps read-only catalogs usable and renders preset content as text", async () => {
  api.ReadAgentPresets.mockResolvedValueOnce({ ...catalog(), writable: false })
  api.ReadAgentPreset.mockResolvedValueOnce("<button>read</button>")
  await open()
  expect(q(".agent-preset-set")).toBeNull()
  q('[data-preset="minimal"] button').click()
  await wait()
  expect(api.ReadAgentPreset).toHaveBeenCalledWith("host", "minimal")
  expect(q("pre button")).toBeNull()
  expect(q(".agent-preset-content pre").textContent).toBe("<button>read</button>")
})
it("discards an unverified form and requires fresh readback without a write retry", async () => {
  api.ReadAgentPresets.mockResolvedValueOnce(catalog("minimal", 4))
  api.SetDefaultAgentPreset.mockRejectedValueOnce(new Error("settings/unverified"))
  await open()
  q(".agent-presets-reset").click()
  q(".agent-preset-confirm .primary").click()
  await wait()
  expect(q(".agent-presets-reset")).toBeNull()
  expect(q("[role=alert]").textContent).toContain(tr("已写入，未能核对。请检查主机设置。"))
  q(".agent-presets-refresh").click()
  await wait()
  expect(api.SetDefaultAgentPreset).toHaveBeenCalledTimes(1)
  expect(q('[data-preset="standard"] h3').textContent).toContain(tr(" · 默认"))
})
