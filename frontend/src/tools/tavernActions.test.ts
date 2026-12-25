// @vitest-environment jsdom
import { afterEach, beforeEach, beforeAll, expect, it, vi } from "vitest"
import type { ToolContext } from "../shell"
import { tavern } from "./tavern"

const service = vi.hoisted(() => ({
  Live2D: vi.fn(),
  TavernPersonas: vi.fn(),
  TavernShelf: vi.fn(),
  TavernChat: vi.fn(),
  TavernDeleteMessage: vi.fn(),
  TavernDeleteFrom: vi.fn(),
  TavernUndoDeleteFrom: vi.fn(),
  TavernSendOnly: vi.fn(),
  TavernNarrate: vi.fn(),
  TavernContinueReply: vi.fn(),
  TavernImpersonate: vi.fn(),
}))
const listen = vi.hoisted(() => vi.fn())
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("../api", () => ({ api: {} }))
vi.mock("@wailsio/runtime", () => ({ Events: { On: listen }, System: { IsMobile: () => false } }))

const room = {
  id: "room",
  user: "U",
  messages: [{ role: "assistant", content: "First" }],
  branches: [{ node: 7, speaker: "A", choices: [] }],
}
const blank = { ...room, messages: [], branches: [] }
const q = <T extends HTMLElement = HTMLInputElement>(selector: string) => document.querySelector<T>(selector)!
const click = (text: string, parent = "body") =>
  [...q(parent).querySelectorAll("button")].find(b => b.textContent === text)!.click()
const draft = () => q<HTMLTextAreaElement>('textarea[aria-label="酒馆消息"]')
const enableModel = () => {
  q("input[placeholder=模型名称]").value = "model"
  q("input[type=url]").value = "https://example.invalid"
}
let dispose: ReturnType<typeof tavern.mount>
const off = vi.fn()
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
  vi.resetAllMocks()
  listen.mockReturnValue(off)
  service.Live2D.mockResolvedValue({ installed: false })
  service.TavernPersonas.mockResolvedValue({ personas: [{ id: "p", name: "Captain" }], defaultPersonaId: "p" })
  service.TavernShelf.mockResolvedValue([
    { card: { id: "owner", name: "A" }, chats: [{ id: "room", updatedAt: 1 }] },
  ])
  service.TavernChat.mockResolvedValue(room)
  document.body.innerHTML = "<section id='root'></section><div id='notice'></div>"
  dispose = tavern.mount(q("#root"), {} as ToolContext)
  await vi.waitFor(() => expect(q(".tavern-bubble")).toBeTruthy())
})
afterEach(() => {
  dispose?.()
  document.body.replaceChildren()
})

it("confirms branch deletion separately and consumes only the token returned by this library", async () => {
  expect(q("[aria-label=你的名字]").placeholder).toContain("Captain")
  service.TavernDeleteFrom.mockResolvedValue({ token: "removed", chat: blank })
  service.TavernUndoDeleteFrom.mockResolvedValue(room)
  draft().value = "Draft"
  click("从此删除")
  click("取消", "dialog")
  await vi.waitFor(() =>
    expect(
      [...q(".tavern-branches").querySelectorAll("button")].find(b => b.textContent === "从此删除")?.disabled,
    ).toBe(false),
  )
  expect(service.TavernDeleteFrom).not.toHaveBeenCalled()
  click("从此删除")
  click("删除", "dialog")
  await vi.waitFor(() => expect(q(".tavern-bubble")).toBeNull())
  expect(service.TavernDeleteFrom).toHaveBeenCalledExactlyOnceWith("owner", "room", 7)
  expect(service.TavernDeleteMessage).not.toHaveBeenCalled()
  click("撤销分支删除")
  await vi.waitFor(() => expect(q(".tavern-bubble").textContent).toContain("First"))
  expect(service.TavernUndoDeleteFrom).toHaveBeenCalledExactlyOnceWith("owner", "room", "removed")
  expect(draft().value).toBe("Draft")
})
it("keeps a failed single deletion visible and offers no subtree undo for a successful retry", async () => {
  service.TavernDeleteMessage.mockRejectedValueOnce(new Error("tavern/unknown-branch")).mockResolvedValue(blank)
  click("仅删此条")
  click("删除", "dialog")
  await vi.waitFor(() => expect(q("dialog .problem").textContent).toContain("重新打开"))
  expect(q(".tavern-bubble").textContent).toContain("First")
  click("删除", "dialog")
  await vi.waitFor(() => expect(q(".tavern-bubble")).toBeNull())
  expect(service.TavernDeleteFrom).not.toHaveBeenCalled()
  expect([...q("#root").querySelectorAll("button")].find(b => b.textContent === "撤销分支删除")?.hidden).toBe(true)
})
it("saves the literal line or narrator without model settings and excludes narrator from regeneration", async () => {
  service.TavernSendOnly.mockResolvedValue(room)
  draft().value = "  Hello  "
  click("只发台词")
  await vi.waitFor(() => expect(draft().value).toBe(""))
  expect(service.TavernSendOnly).toHaveBeenCalledExactlyOnceWith("owner", "room", "  Hello  ")
  service.TavernNarrate.mockResolvedValue({
    ...room,
    branches: [{ ...room.branches[0], speaker: "Sea", narrator: true }],
  })
  draft().value = "Night"
  click("旁白")
  q("dialog input").value = "Sea"
  click("插入旁白", "dialog")
  await vi.waitFor(() => expect(q(".tavern-bubble strong").textContent).toBe("Sea"))
  expect(service.TavernNarrate).toHaveBeenCalledExactlyOnceWith("owner", "room", "Night", "Sea")
  expect(q(".tavern-branches").textContent).not.toMatch(/重新生成|续写/)
})
it("continues the selected message while keeping the user's draft", async () => {
  enableModel()
  draft().value = "Draft"
  let resolve!: (value: typeof room) => void
  const result = new Promise<typeof room>(done => {
    resolve = done
  })
  service.TavernContinueReply.mockReturnValue(result)
  click("续写")
  expect(service.TavernContinueReply).toHaveBeenCalledWith(
    "owner",
    "room",
    7,
    expect.any(String),
    expect.objectContaining({ model: "model" }),
    expect.anything(),
  )
  listen.mock.calls[0][1]({ data: " second" })
  expect(q(".tavern-pending").textContent).toBe("First second")
  resolve({ ...room, messages: [{ role: "assistant", content: "First second" }] })
  await vi.waitFor(() => expect(q(".tavern-pending")).toBeNull())
  expect(draft().value).toBe("Draft")
  expect(off).toHaveBeenCalledOnce()
})
it("keeps an impersonation private until the user explicitly replaces their draft", async () => {
  enableModel()
  draft().value = "keep"
  service.TavernImpersonate.mockResolvedValue("suggestion")
  click("代写")
  await vi.waitFor(() => expect(q("dialog textarea").value).toBe("suggestion"))
  expect(draft().value).toBe("keep")
  click("替换输入框内容", "dialog")
  expect(draft().value).toBe("suggestion")
  expect(service.TavernSendOnly).not.toHaveBeenCalled()
  expect(q(".tavern-log").textContent).not.toContain("suggestion")
  expect(off).toHaveBeenCalledOnce()
})
