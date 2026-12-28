// @vitest-environment jsdom
import { afterEach, beforeAll, beforeEach, expect, it, vi } from "vitest"
import type { ToolContext } from "../shell"
import { tavern } from "./tavern"

const service = vi.hoisted(() => ({
  Live2D: vi.fn(),
  TavernShelf: vi.fn(),
  TavernPersonas: vi.fn(async () => ({ personas: [], defaultPersonaId: "" })),
  TavernChat: vi.fn(),
  TavernSend: vi.fn(),
  TavernImportCard: vi.fn(),
  TavernImportChat: vi.fn(),
  TavernExportCard: vi.fn(),
  TavernExportChat: vi.fn(),
  TavernPreviewMigration: vi.fn(),
  TavernConfirmMigration: vi.fn(),
}))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("../api", () => ({ api: {} }))
vi.mock("@wailsio/runtime", () => import("../ohos"))

const card = { id: "card", name: "Star" }
const chat = {
  id: "room",
  user: "User",
  messages: [
    {
      role: "assistant",
      content:
        "[expression:calm] **Hi!** <script>blocked</script> [page](https://example.invalid) ![note](https://example.invalid)",
    },
  ],
}
const select = <T extends HTMLElement = HTMLInputElement>(selector: string) => document.querySelector<T>(selector)!
const click = (label: string) =>
  [...document.querySelectorAll("button")].find(b => b.textContent === label)!.click()
const settle = () => vi.advanceTimersByTimeAsync(0)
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
  vi.stubEnv("MODE", "ohos")
  vi.useFakeTimers()
  const root = document.createElement("section")
  const notice = document.createElement("div")
  notice.id = "notice"
  document.body.replaceChildren(root, notice)
  service.TavernShelf.mockResolvedValue([{ card, chats: [{ id: chat.id, updatedAt: 1 }] }])
  service.TavernChat.mockResolvedValue(chat)
  dispose = tavern.mount(root, {} as ToolContext)
  await settle()
})
afterEach(() => {
  dispose?.()
  document.body.replaceChildren()
  vi.useRealTimers()
  vi.unstubAllEnvs()
  vi.unstubAllGlobals()
  vi.resetAllMocks()
})

it("uses only safe markdown, no stage, and streams by a rawfile-compatible request id", async () => {
  expect(service.Live2D).not.toHaveBeenCalled()
  expect(select(".live2d")).toBeNull()
  expect(select(".markdown strong").textContent).toBe("Hi!")
  expect(select(".markdown").textContent).not.toContain("expression")
  expect(document.querySelector(".markdown :is(script,a,img,iframe)")).toBeNull()
  const random = vi.fn(crypto.getRandomValues.bind(crypto))
  vi.stubGlobal("crypto", { getRandomValues: random })
  select("input[type=url]").value = "https://example.invalid"
  select("input[placeholder=模型名称]").value = "fixture"
  select("textarea").value = "Welcome"
  expect(service.TavernSend).not.toHaveBeenCalled()
  let finish!: (response: typeof chat) => void
  service.TavernSend.mockReturnValue(new Promise(resolve => (finish = resolve)))
  click("发送")
  const id = service.TavernSend.mock.calls[0][3]
  expect(id).toMatch(/^[a-f0-9]{8}-[a-f0-9]{4}-4[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$/)
  expect(random).toHaveBeenCalledOnce()
  window.dshReceive(JSON.stringify({ event: "tavern:" + id, data: "<b>Reply</b>" }))
  expect(select(".tavern-pending").textContent).toBe("<b>Reply</b>")
  expect(select(".tavern-pending b")).toBeNull()
  finish({ ...chat, messages: [{ role: "assistant", content: "Reply" }] })
  await settle()
  expect(select(".markdown").textContent?.trim()).toBe("Reply")
  expect(select("textarea").value).toBe("")
  expect(service.Live2D).not.toHaveBeenCalled()
})

it("uses native file methods and refreshes the shelf only after a successful import", async () => {
  service.TavernImportCard.mockResolvedValueOnce(null).mockResolvedValueOnce(card)
  service.TavernImportChat.mockResolvedValue(chat)
  click("导入角色卡")
  await settle()
  expect(service.TavernShelf).toHaveBeenCalledOnce()
  click("导入角色卡")
  await settle()
  expect(service.TavernShelf).toHaveBeenCalledTimes(2)
  click("导入 JSONL")
  await settle()
  expect(service.TavernImportChat).toHaveBeenCalledExactlyOnceWith("card")
  expect(service.TavernChat).toHaveBeenLastCalledWith("card", "room")
  service.TavernExportChat.mockResolvedValue(true)
  service.TavernExportCard.mockResolvedValueOnce(false)
  click("导出当前角色卡")
  await settle()
  expect(service.TavernExportCard).toHaveBeenCalledExactlyOnceWith("card", false)
  expect(select("#notice").textContent).toBe("")
  const notes = select(".tavern-delete-chat").closest("details")!
  expect(notes.textContent).toContain("初始记录和当前分支都可能包含原始模型请求、提示词和隐藏值。分享前请检查原文件。")
  expect(notes.textContent).toContain("当前分支导出为 JSONL，包含候选消息。")
  click("导出当前分支")
  await settle()
  expect(service.TavernExportChat).toHaveBeenCalledExactlyOnceWith("card", "room", false)
  expect(select("#notice").textContent).toBe("对话已导出")
  click("导出初始记录")
  await settle()
  expect(service.TavernExportChat).toHaveBeenLastCalledWith("card", "room", true)
})

it("allows only ZIP migration, requiring an explicit confirmation after preview", async () => {
  service.TavernPreviewMigration.mockResolvedValue({
    id: "preview",
    version: 5,
    cards: 1,
    books: 0,
    chats: 1,
    messages: 2,
    alternatives: 0,
    skipped: 0,
    personas: 0,
    presets: 0,
    globals: 0,
  })
  click("迁移旧版酒馆")
  expect(select("dialog").textContent).not.toContain("目录")
  click("选择备份 ZIP")
  await settle()
  expect(service.TavernPreviewMigration).toHaveBeenCalledExactlyOnceWith(true)
  expect(service.TavernConfirmMigration).not.toHaveBeenCalled()
  click("确认导入")
  await settle()
  expect(service.TavernConfirmMigration).toHaveBeenCalledExactlyOnceWith("preview")
  expect(service.TavernShelf).toHaveBeenCalledTimes(2)
})

it.each([
  ["share/dialog", "无法打开文件选择器。"],
  ["share/read", "无法读取所选文件，请检查文件是否仍可访问。"],
  ["share/write", "无法保存文件，请检查可用空间和写入权限。"],
  ["open /private/fixture/character.json: failed", "酒馆操作失败，请检查数据后重试。"],
])("ArkWeb maps native errors without exposing a staging path: %s", async (code, message) => {
  if (code === "share/write") {
    service.TavernExportCard.mockRejectedValueOnce(new Error(code))
    click("导出当前角色卡")
  } else {
    service.TavernImportCard.mockRejectedValueOnce(new Error(code))
    click("导入角色卡")
  }
  await settle()
  expect(select("#notice").textContent).toBe(message)
  expect(service.TavernShelf).toHaveBeenCalledOnce()
})
