// @vitest-environment jsdom
import { afterEach, beforeAll, beforeEach, expect, it, vi } from "vitest"
import { applyLanguage, tr } from "../i18n"
import type { ToolContext } from "../shell"
import { plugins } from "./extensions"

const service = vi.hoisted(() => ({
  ReadHostPlugins: vi.fn(),
  ReadNativePanels: vi.fn(),
  ReadNativePanel: vi.fn(),
}))
const connection = vi.hoisted(() => vi.fn())
vi.mock("../api", () => ({ api: { promptConnection: connection }, subscribe: () => () => {} }))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)

const item = { package: "@lab/usage", title: "Usage", revision: "opaque" }
const root = document.createElement("div")
const query = <T extends HTMLElement = HTMLButtonElement>(selector: string) => document.querySelector<T>(selector)!
const settle = () => new Promise<void>(resolve => setTimeout(resolve, 0))
let dispose: ReturnType<typeof plugins.mount>

beforeAll(() => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
})
beforeEach(() => {
  vi.resetAllMocks()
  root.replaceChildren()
  document.body.replaceChildren(root)
  connection.mockResolvedValue("first")
  service.ReadHostPlugins.mockResolvedValue({ items: [] })
  service.ReadNativePanels.mockResolvedValue({ items: [item] })
})
afterEach(async () => {
  dispose?.()
  document.body.replaceChildren()
  await applyLanguage("zh")
})

async function select(type: string) {
  const select = query<HTMLSelectElement>("select")
  select.value = type
  select.dispatchEvent(new Event("change"))
  await settle()
}
async function mount() {
  dispose = plugins.mount(root, { host: "Example", sessionID: "chat" } as ToolContext)
  expect(service.ReadNativePanels).not.toHaveBeenCalled()
  await select("panels")
}

it("opens only on request, signs the read-only snapshot and refreshes the same global panel", async () => {
  await applyLanguage("en")
  await mount()
  expect(service.ReadNativePanels).toHaveBeenCalledExactlyOnceWith("first", "en")
  expect(service.ReadNativePanel).not.toHaveBeenCalled()
  const search = query<HTMLInputElement>("input")
  search.value = "other"
  search.dispatchEvent(new Event("input"))
  expect(root.textContent).toContain(tr("没有匹配的插件"))
  search.value = "@lab"
  search.dispatchEvent(new Event("input"))
  expect(service.ReadNativePanels).toHaveBeenCalledTimes(1)
  // Same global fields as examples/plugins/dsh-go-example-usage after binding.
  service.ReadNativePanel.mockResolvedValueOnce({
    view: {
      type: "stack",
      children: [
        { type: "row", children: [{ type: "metric", label: "Today", value: "0" }] },
        { type: "chart", kind: "bar", categories: ["Mon", "Tue"], series: [{ name: "tokens", values: [0, 0] }] },
        { type: "keyValue", items: [["Input", "0"]] },
        { type: "list", items: [] },
      ],
    },
  })
  query(".tool-card button").click()
  await settle()
  expect(service.ReadNativePanel).toHaveBeenCalledExactlyOnceWith("first", "en", "opaque")
  expect(query("dialog").textContent).toContain(item.package)
  expect(query(".dsh-ui-metric").textContent).toContain("Today")
  expect(query(".dsh-ui-chart").textContent).toContain("tokens")
  expect(query(".dsh-ui-pairs").textContent).toContain("Input")
  expect(query(".dsh-ui-empty").textContent).toContain(tr("暂无数据"))
  service.ReadNativePanel.mockResolvedValueOnce({ view: { type: "text", text: "<a>Updated</a>" } })
  query("dialog .tool-row button").click()
  await settle()
  expect(service.ReadNativePanel).toHaveBeenCalledTimes(2)
  expect(query("dialog").textContent).toContain("<a>Updated</a>")
  expect(document.querySelector("dialog a,dialog iframe,dialog .dsh-ui-metric")).toBeNull()
  connection.mockResolvedValue("second")
  query("dialog .tool-row button").click()
  await settle()
  expect(service.ReadNativePanel).toHaveBeenCalledTimes(2)
  expect(document.querySelector("dialog, .tool-card")).toBeNull()
  expect(root.textContent).toContain(tr("连接已更换，请重新打开「插件」。"))
})

it("closes a retired selection and never falls back to a web view or displays host errors", async () => {
  await mount()
  service.ReadNativePanel.mockResolvedValueOnce({ view: { type: "actions", items: [{ label: "private" }] } })
  query(".tool-card button").click()
  await settle()
  expect(query("dialog .problem").textContent).toContain(tr("此面板没有可显示的只读内容。"))
  expect(document.body.textContent).not.toContain("private")
  service.ReadNativePanel.mockRejectedValueOnce(new Error("panels/stale"))
  query("dialog .tool-row button").click()
  await settle()
  expect(document.querySelector("dialog, .tool-card")).toBeNull()
  expect(root.textContent).toContain(tr("面板已变更，请刷新列表后重新打开。"))
  service.ReadNativePanels.mockRejectedValueOnce(new Error("private"))
  query(".tool-row button").click()
  await settle()
  expect(root.textContent).not.toContain("private")
  expect(root.textContent).toContain(tr("无法读取插件面板，请稍后刷新。"))
})

it("cancels pending views on exit and discards late replies", async () => {
  const cancel = vi.fn()
  let finish!: (value: unknown) => void
  const pending = new Promise(resolve => (finish = resolve))
  service.ReadNativePanel.mockReturnValueOnce(Object.assign(pending, { cancel }))
  await mount()
  query(".tool-card button").click()
  await settle()
  await select("bundle")
  expect(cancel).toHaveBeenCalledOnce()
  finish({ view: { type: "text", text: "private" } })
  await settle()
  expect(document.querySelector("dialog, .dsh-plugin-view")).toBeNull()
  expect(document.body.textContent).not.toContain("private")
})

it.each(["zh", "ja", "es", "ko", "ru"])("translates unavailable bridges in %s", async language => {
  await applyLanguage(language)
  service.ReadNativePanels.mockRejectedValueOnce(new Error("panels/unsupported"))
  await mount()
  expect(service.ReadNativePanels).toHaveBeenCalledExactlyOnceWith("first", language)
  expect(query(".problem").textContent).toBe(tr("此连接未提供原生面板。请使用主机所有者直连，并确认主机已启用插件桥。"))
  expect(service.ReadNativePanel).not.toHaveBeenCalled()
})
