// @vitest-environment jsdom
import { afterEach, beforeEach, beforeAll, expect, it, vi } from "vitest"
import type { ToolContext } from "../shell"
import { tavern } from "./tavern"

const service = vi.hoisted(() => ({
  Live2D: vi.fn(),
  TavernShelf: vi.fn(),
  TavernPersonas: vi.fn(),
  TavernChat: vi.fn(),
  TavernPreviewDeepSeek: vi.fn(),
  TavernDiscardDeepSeek: vi.fn(),
  TavernImportDeepSeek: vi.fn(),
  TavernPreviewMigration: vi.fn(),
  TavernSend: vi.fn(),
}))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("../api", () => ({ api: {} }))
vi.mock("@wailsio/runtime", () => ({ Events: {}, System: { IsMobile: () => false } }))

const imported = { sessionId: "s0", cardId: "new", chatId: "room" }
const shelf = [
  {
    card: { id: "new", name: "Pine" },
    chats: [
      { id: "other", updatedAt: 3 },
      { id: "room", updatedAt: 1 },
    ],
  },
]
const chat = {
  id: "room",
  title: "Pine",
  user: "Me",
  messages: [{ role: "assistant", content: "Welcome" }],
  branches: [{ node: 1, speaker: "Pine", choices: [] }],
}
const session = { id: "s0", title: "Pine", updatedAt: "2025-09-12T17:30:00Z", messageCount: 83 }
const preview = { id: "archive", sessions: [session] }
const q = <T extends HTMLElement = HTMLButtonElement>(css: string) => document.querySelector<T>(css)!
const tick = () => vi.advanceTimersByTimeAsync(0)
const click = async (css: string) => {
  q(css).click()
  await tick()
}
const pick = () => click(".tavern-deepseek-pick")
const submit = ".tavern-deepseek-import"
const check = ".tavern-deepseek-list input"
const dialog = () => q<HTMLDialogElement>("dialog.tavern-deepseek")
const search = async (text: string) => {
  const input = q<HTMLInputElement>("dialog input[type=search]")
  input.value = text
  input.dispatchEvent(new Event("input"))
  await tick()
}
let dispose: ReturnType<typeof tavern.mount>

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
  vi.useFakeTimers()
  service.Live2D.mockResolvedValue({ installed: false })
  service.TavernPersonas.mockResolvedValue({ personas: [], defaultPersonaId: "" })
  service.TavernShelf.mockResolvedValueOnce([]).mockResolvedValue(shelf)
  service.TavernChat.mockResolvedValue(chat)
  service.TavernPreviewDeepSeek.mockResolvedValue(preview)
  service.TavernImportDeepSeek.mockResolvedValue([imported])
  document.body.innerHTML = "<section id='root'></section><div id='notice'></div>"
  dispose = tavern.mount(q("#root"), {} as ToolContext)
  await tick()
  await click(".tavern-deepseek-launch")
})
afterEach(() => {
  dispose?.()
  document.body.replaceChildren()
  vi.useRealTimers()
  vi.unstubAllEnvs()
})

it("keeps explicit selections across pages and title searches, then opens the first in archive order", async () => {
  expect(dialog().textContent).toContain("本机处理")
  expect(dialog().textContent).toContain("导入不会调用模型")
  expect(service.TavernPreviewDeepSeek).not.toHaveBeenCalled()
  const sessions = Array.from({ length: 42 }, (_, i) => ({ ...session, id: "s" + i, title: "Pine " + i }))
  service.TavernPreviewDeepSeek.mockResolvedValueOnce({ ...preview, sessions })
  await pick()
  expect(q(submit).disabled).toBe(true)
  expect(dialog().textContent).toContain("83 条消息")
  expect(document.querySelectorAll(check)).toHaveLength(30)
  await click(".tavern-deepseek-list > button")
  expect(document.querySelectorAll(check)).toHaveLength(42)
  await search("pine 40")
  expect(document.querySelectorAll(check)).toHaveLength(1)
  await click(check)
  await search("no match")
  expect(dialog().textContent).toContain("没有匹配")
  await search("")
  await click(check)
  await search("pine 40")
  expect(q<HTMLInputElement>(check).checked).toBe(true)
  expect(dialog().textContent).toContain("已选 2 段")
  service.TavernImportDeepSeek.mockResolvedValue([
    imported,
    { sessionId: "s40", cardId: "more", chatId: "another" },
  ])
  q(submit).click()
  q(submit).click()
  await tick()
  expect(service.TavernImportDeepSeek).toHaveBeenCalledExactlyOnceWith("archive", ["s0", "s40"])
  expect(service.TavernChat).toHaveBeenCalledExactlyOnceWith("new", "room")
  expect(q<HTMLSelectElement>("[aria-label=选择酒馆对话]").value).toBe("room")
  expect(q(".tavern-log").textContent).toContain("Welcome")
  expect(q("#notice").textContent).toContain("已导入 2")
  expect(dialog()).toBeNull()
  expect(service.TavernPreviewMigration).not.toHaveBeenCalled()
  expect(service.TavernSend).not.toHaveBeenCalled()
})

it("opens existing conversations without submitting or exposing untrusted titles", async () => {
  service.TavernPreviewDeepSeek.mockResolvedValueOnce({
    ...preview,
    sessions: [{ ...session, title: "<img src=x> token=fixture", imported }],
  })
  await pick()
  expect(dialog().querySelector("img")).toBeNull()
  expect(dialog().textContent).not.toContain("fixture")
  expect(q(submit).hidden).toBe(true)
  const title = "token=fixture"
  service.TavernShelf.mockResolvedValueOnce([
    { ...shelf[0], card: { id: "new", name: title, description: title } },
  ])
  service.TavernChat.mockResolvedValueOnce({ ...chat, title, branches: [{ ...chat.branches[0], speaker: title }] })
  await click(".tavern-deepseek-existing")
  expect(q("#root").textContent).not.toContain("fixture")
  expect(service.TavernDiscardDeepSeek).toHaveBeenCalledExactlyOnceWith("archive")
  expect(service.TavernImportDeepSeek).not.toHaveBeenCalled()
  expect(service.TavernChat).toHaveBeenCalledExactlyOnceWith("new", "room")
})

it("handles cancellation, empty archives, invalid exports, replacement and closing", async () => {
  vi.stubEnv("MODE", "ohos")
  service.TavernPreviewDeepSeek.mockResolvedValueOnce(null)
    .mockResolvedValueOnce({ id: "empty", sessions: [] })
    .mockRejectedValueOnce(new Error("tavern/deepseek-export"))
    .mockRejectedValueOnce(new Error("private path"))
    .mockResolvedValueOnce(preview)
    .mockResolvedValueOnce({ ...preview, id: "another" })
  await pick()
  expect(dialog().textContent).toContain("已取消")
  await pick()
  expect(dialog().textContent).toContain("没有可导入")
  await pick()
  expect(dialog().textContent).toContain("文件损坏")
  await pick()
  expect(dialog().textContent).not.toContain("private path")
  await pick()
  await click(check)
  await pick()
  expect(q(submit).disabled).toBe(true)
  dialog().close()
  await tick()
  expect(service.TavernDiscardDeepSeek.mock.calls).toEqual([["empty"], ["archive"], ["another"]])
  expect(service.TavernImportDeepSeek).not.toHaveBeenCalled()
})

it("discards a late preview without reviving a retired page", async () => {
  let done!: (p: typeof preview) => void
  service.TavernPreviewDeepSeek.mockImplementationOnce(() => new Promise(resolve => (done = resolve)))
  await pick()
  dispose?.()
  done(preview)
  await tick()
  expect(service.TavernDiscardDeepSeek).toHaveBeenCalledExactlyOnceWith("archive")
  expect(dialog()).toBeNull()
})

it("requires another file review after a changed or unconfirmed import", async () => {
  service.TavernImportDeepSeek.mockRejectedValueOnce(new Error("tavern/migration-changed")).mockResolvedValueOnce(
    null,
  )
  await pick()
  await click(check)
  await click(submit)
  expect(dialog().textContent).toContain("数据发生了变化")
  expect(q(submit).hidden).toBe(true)
  await click(submit)
  expect(service.TavernImportDeepSeek).toHaveBeenCalledOnce()
  await pick()
  await click(check)
  await click(submit)
  expect(dialog().textContent).toContain("无法确认导入结果")
  expect(service.TavernChat).not.toHaveBeenCalled()
})

it("retries only opening after a saved import when the shelf or chat cannot be confirmed", async () => {
  service.TavernShelf.mockResolvedValueOnce([])
  service.TavernChat.mockRejectedValueOnce(new Error("read"))
  await pick()
  await click(check)
  await click(submit)
  expect(q(submit).textContent).toBe("打开对话")
  expect(service.TavernChat).not.toHaveBeenCalled()
  await click(submit)
  expect(dialog().textContent).toContain("暂时无法打开")
  await click(submit)
  expect(q(".tavern-log").textContent).toContain("Welcome")
  expect(service.TavernImportDeepSeek).toHaveBeenCalledOnce()
})
