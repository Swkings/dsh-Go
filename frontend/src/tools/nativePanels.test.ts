// @vitest-environment jsdom
import { afterEach, beforeAll, beforeEach, expect, it, vi } from "vitest"
import { applyLanguage, tr } from "../i18n"
import type { ToolContext } from "../shell"
import { plugins } from "./extensions"

const service = vi.hoisted(() => ({
  ReadHostPlugins: vi.fn(),
  ReadNativePanels: vi.fn(),
  ReadNativePanel: vi.fn(),
  InvokeNativePanelCopy: vi.fn(),
}))
const connection = vi.hoisted(() => vi.fn())
vi.mock("../api", () => ({ api: { promptConnection: connection }, subscribe: () => () => {} }))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)

const writeText = vi.fn()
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
  vi.stubGlobal("navigator", { clipboard: { writeText }, languages: ["zh"] })
  root.replaceChildren()
  document.body.replaceChildren(root)
  connection.mockResolvedValue("first")
  service.ReadHostPlugins.mockResolvedValue({ items: [] })
  service.ReadNativePanels.mockResolvedValue({ items: [item] })
})
afterEach(async () => {
  dispose?.()
  vi.unstubAllGlobals()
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
  expect(document.querySelector(".native-panel-copy")).toBeNull()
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

async function mountCopy() {
  await mount()
  service.ReadNativePanel.mockResolvedValue({
    view: { type: "metric", label: "Calls", value: "12" },
    copyAction: { label: "Copy report", ticket: "one-use", panelId: "daily", version: "1.0.0" },
  })
  query(".tool-card button").click()
  await settle()
  query(".native-panel-copy button").click()
}

it("confirms the specific plugin before invoking once, then previews plain text before copying", async () => {
  const text = "<a>Example</a>\nCalls: 12"
  service.InvokeNativePanelCopy.mockResolvedValue({ text })
  await mountCopy()
  expect(query(".native-panel-copy code").textContent).toContain("@lab/usage@1.0.0 · daily / copy")
  query(".native-panel-copy button").click()
  expect(service.InvokeNativePanelCopy).not.toHaveBeenCalled()
  query(".native-panel-copy button").click()
  const confirm = query(".native-panel-copy .danger")
  confirm.click()
  confirm.click()
  await settle()
  expect(service.InvokeNativePanelCopy).toHaveBeenCalledExactlyOnceWith("first", "zh", "opaque", "one-use")
  expect(writeText).not.toHaveBeenCalled()
  const preview = query<HTMLTextAreaElement>(".native-panel-copy textarea")
  expect(preview.value).toBe(text)
  expect(preview.readOnly).toBe(true)
  expect(document.querySelector("dialog a")).toBeNull()
  writeText.mockRejectedValueOnce(new Error("denied"))
  query(".native-panel-copy button").click()
  await settle()
  expect(query(".native-panel-copy").textContent).toContain(tr("无法访问剪贴板，请选中文本手动复制"))
  query(".native-panel-copy button").click()
  await settle()
  expect(writeText).toHaveBeenLastCalledWith(text)
  expect(service.InvokeNativePanelCopy).toHaveBeenCalledOnce()
  expect(query(".native-panel-copy").textContent).toContain(tr("已复制"))
})

it.each(["panels/copy-stale", "panels/copy-unsupported", "private server error"])(
  "keeps the snapshot but never retries a failed copy (%s)",
  async code => {
    await mountCopy()
    service.InvokeNativePanelCopy.mockRejectedValueOnce(new Error(code))
    query(".native-panel-copy .danger").click()
    await settle()
    expect(query(".dsh-ui-metric").textContent).toContain("Calls")
    expect(query(".native-panel-copy .problem").textContent).not.toContain(code)
    expect(document.querySelector(".native-panel-copy button")).toBeNull()
    if (code === "panels/copy-stale")
      expect(query(".native-panel-copy").textContent).toContain(tr("面板或数据已变更。请刷新后重新核对。"))
    query("dialog > .tool-row button").click()
    await settle()
    expect(query(".native-panel-copy button").textContent).toBe(tr("向插件请求复制内容"))
    expect(service.InvokeNativePanelCopy).toHaveBeenCalledOnce()
    expect(writeText).not.toHaveBeenCalled()
  },
)

it("clears the retired panel when an action loses its connection", async () => {
  await mountCopy()
  service.InvokeNativePanelCopy.mockRejectedValueOnce(new Error("dsh/disconnected"))
  query(".native-panel-copy .danger").click()
  await settle()
  expect(document.querySelector("dialog, .tool-card")).toBeNull()
  expect(root.textContent).toContain(tr("连接已更换，请重新打开「插件」。"))
  expect(writeText).not.toHaveBeenCalled()
})

it("blocks refresh in flight and discards the callback on close", async () => {
  await mountCopy()
  const cancel = vi.fn()
  let finish!: (value: unknown) => void
  const pending = new Promise(resolve => (finish = resolve))
  service.InvokeNativePanelCopy.mockReturnValueOnce(Object.assign(pending, { cancel }))
  query(".native-panel-copy .danger").click()
  expect(query("dialog > .tool-row button").disabled).toBe(true)
  query("dialog header button").click()
  expect(cancel).toHaveBeenCalledOnce()
  finish({ text: "private" })
  await settle()
  expect(document.querySelector("dialog, textarea")).toBeNull()
  expect(writeText).not.toHaveBeenCalled()
})
