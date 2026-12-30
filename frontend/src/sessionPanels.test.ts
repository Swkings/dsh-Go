// @vitest-environment jsdom
import { afterEach, beforeAll, beforeEach, expect, it, vi } from "vitest"
import type { ChatEvent } from "./api"
import { Chat } from "./chat"
import { applyLanguage, tr } from "./i18n"

const api = vi.hoisted(() => ({
  onChat: vi.fn(),
  watch: vi.fn(),
  unwatch: vi.fn(),
  inbox: vi.fn(async () => ({ items: [] })),
}))
const service = vi.hoisted(() => ({
  ReadSessionPanels: vi.fn(),
  ReadSessionPanel: vi.fn(),
  ReadNativePanels: vi.fn(),
  ReadNativePanel: vi.fn(),
  InvokeNativePanelCopy: vi.fn(),
}))
vi.mock("./api", () => ({ api, subscribe: () => vi.fn(), rpc: async () => null }))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)

let chat: Chat
let emit: (event: ChatEvent) => void
const item = { package: "dsh-go-example-usage", title: "Usage", revision: "opaque" }
const q = <T extends HTMLElement = HTMLButtonElement>(selector: string) => document.querySelector<T>(selector)!
const snapshot = (scope = "snapshot") => emit({ type: "snapshot", sessionId: "a", scope, messages: [] })
const settle = () => new Promise<void>(resolve => setTimeout(resolve, 0))

beforeAll(() => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
})
beforeEach(async () => {
  await applyLanguage("en")
  vi.resetAllMocks()
  api.onChat.mockImplementation(fn => (emit = fn))
  vi.stubGlobal("ResizeObserver", class { observe() {} })
  service.ReadSessionPanels.mockResolvedValue({ items: [item] })
  chat = new Chat(vi.fn(), vi.fn(), vi.fn())
  chat.bindConnection(Promise.resolve("owner"))
  document.body.replaceChildren(chat.root, chat.panels.button)
  chat.open("a")
})
afterEach(async () => {
  chat.reset()
  expect(service.ReadNativePanels).not.toHaveBeenCalled()
  expect(service.ReadNativePanel).not.toHaveBeenCalled()
  expect(service.InvokeNativePanelCopy).not.toHaveBeenCalled()
  vi.unstubAllGlobals()
  await applyLanguage("zh")
})

it("opens session.tab on demand, refreshes in scope and never accepts an action", async () => {
  expect(chat.panels.button.hidden).toBe(true)
  snapshot()
  expect(chat.panels.button.hidden).toBe(false)
  expect(service.ReadSessionPanels).not.toHaveBeenCalled()
  chat.panels.button.click()
  await settle()
  expect(service.ReadSessionPanels).toHaveBeenCalledExactlyOnceWith("a", "snapshot", "en")
  expect(service.ReadSessionPanel).not.toHaveBeenCalled()
  expect(q("dialog").textContent).toContain(tr("当前对话的插件面板"))
  service.ReadSessionPanel.mockResolvedValue({
    view: { type: "metric", label: "This chat", value: "0" },
    copyAction: { label: "Copy", ticket: "private" },
  })
  q(".tool-card button").click()
  await settle()
  expect(service.ReadSessionPanel).toHaveBeenCalledExactlyOnceWith("a", "snapshot", "en", "opaque")
  expect(q(".dsh-ui-metric").textContent).toContain("This chat")
  expect(q(".native-panel-copy")).toBeNull()
  expect(document.body.textContent).not.toContain("private")
  service.ReadSessionPanel.mockRejectedValueOnce(new Error("panels/stale"))
  q("dialog:last-of-type .tool-row button").click()
  await settle()
  expect(service.ReadSessionPanel).toHaveBeenCalledTimes(2)
  expect(q("dialog .problem").textContent).toContain(tr("面板已变更，请刷新列表后重新打开。"))
  expect(q(".dsh-ui-metric, .tool-card")).toBeNull()
})

it.each(["switch", "reset", "snapshot", "hide", "remove", "close"])("retires the pending view on %s", async reason => {
  snapshot()
  chat.panels.button.click()
  await settle()
  const cancel = vi.fn()
  let finish!: (reply: unknown) => void
  const pending = new Promise(resolve => (finish = resolve))
  service.ReadSessionPanel.mockReturnValueOnce(Object.assign(pending, { cancel }))
  q(".tool-card button").click()
  await settle()
  if (reason === "switch") chat.open("b")
  if (reason === "reset") emit({ type: "reset", sessionId: "a" })
  if (reason === "snapshot") snapshot("new")
  if (reason === "hide") chat.leaveForeground()
  if (reason === "remove") chat.remove("a")
  if (reason === "close") q<HTMLDialogElement>("dialog").close()
  expect(cancel).toHaveBeenCalledOnce()
  finish({ view: { type: "text", text: "obsolete panel" } })
  await settle()
  expect(q("dialog")).toBeNull()
  expect(document.body.textContent).not.toContain("obsolete panel")
  if (reason === "snapshot") {
    chat.panels.button.click()
    await settle()
    expect(service.ReadSessionPanels).toHaveBeenLastCalledWith("a", "new", "en")
    expect(service.ReadSessionPanel).toHaveBeenCalledOnce()
  }
})

it("does not request panels for remote sessions", () => {
  chat.setCloud(true)
  snapshot()
  expect(chat.panels.button.hidden).toBe(true)
  chat.panels.button.click()
  expect(service.ReadSessionPanels).not.toHaveBeenCalled()
})

it("hides just the scoped capsule and never opens panels from stale clicks or unbound scopes", async () => {
  snapshot()
  chat.panels.setHidden(true)
  expect(chat.panels.button.hidden).toBe(true)
  chat.panels.button.click()
  chat.panels.bind("a", "next")
  expect(chat.panels.button.hidden).toBe(true)
  chat.panels.button.click()
  await settle()
  expect(service.ReadSessionPanels).not.toHaveBeenCalled()
  chat.panels.setHidden(false)
  expect(chat.panels.button.hidden).toBe(false)
  chat.panels.button.click()
  await settle()
  expect(service.ReadSessionPanels).toHaveBeenCalledExactlyOnceWith("a", "next", "en")
  chat.panels.setHidden(true)
  expect(q<HTMLDialogElement>("dialog").open).toBe(true)
  chat.panels.bind("", "")
  chat.panels.setHidden(false)
  expect(chat.panels.button.hidden).toBe(true)
})
