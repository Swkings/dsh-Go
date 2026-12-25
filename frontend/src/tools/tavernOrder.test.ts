// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { locale } from "../i18n"
import type { ToolContext } from "../shell"
import { tavern } from "./tavern"

const service = vi.hoisted(() => ({
  TavernShelf: vi.fn(),
  TavernChat: vi.fn(),
  TavernSendOnly: vi.fn(),
  TavernChange: vi.fn(),
  TavernBooks: vi.fn(),
  TavernUseBook: vi.fn(),
  TavernRegenerate: vi.fn(),
  TavernPersonas: vi.fn(async () => ({ personas: [], defaultPersonaId: "" })),
}))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("../api", () => ({ api: {} }))
vi.mock("./live2d", () => ({ live2d: () => undefined }))
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => vi.fn() } }))

const hour = 3_600_000
function chat(id: string, updatedAt: number, content = id) {
  return {
    id,
    updatedAt,
    user: "User",
    messages: [{ role: "assistant", content }],
    branches: [
      {
        node: 1,
        choices: [
          { node: 1, preview: "first" },
          { node: 2, preview: "second" },
        ],
      },
    ],
  }
}
function picker(label: string) {
  return document.querySelector<HTMLSelectElement>(`select[aria-label="${label}"]`)!
}
const sessions = () => picker("选择酒馆对话")
const ids = () => [...sessions().options].map(option => option.value)
const draft = () => document.querySelector("textarea")!
const tick = () => vi.advanceTimersByTimeAsync(0)

async function select(input: HTMLSelectElement, value: string) {
  input.value = value
  input.dispatchEvent(new Event("change"))
  await tick()
}
async function click(label: string) {
  const button = [...document.querySelectorAll("button")].find(item => item.textContent === label)
  expect(button, label).toBeDefined()
  button!.click()
  await tick()
}

let dispose: ReturnType<typeof tavern.mount>
beforeEach(async () => {
  vi.useFakeTimers()
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
    this.remove()
  }
  service.TavernShelf.mockResolvedValue([
    {
      card: { id: "bird", name: "Bird" },
      chats: [
        { id: "new", updatedAt: 2 * hour },
        { id: "old", updatedAt: hour },
      ],
    },
    { card: { id: "sea", name: "Sea" }, chats: [] },
  ])
  service.TavernChat.mockImplementation(async (_, id) => chat(id, id === "new" ? 2 * hour : hour))
  const root = document.createElement("section")
  document.body.append(root)
  dispose = tavern.mount(root, {} as ToolContext)
  await tick()
  await select(sessions(), "old")
})
afterEach(() => {
  if (dispose) dispose()
  document.body.replaceChildren()
  vi.useRealTimers()
  vi.clearAllMocks()
})

it("moves a saved older chat first and reopens it by default on return without reloading the shelf", async () => {
  const saved = chat("old", 3 * hour, "sent")
  service.TavernSendOnly.mockResolvedValue(saved)
  draft().value = "sent"
  await click("只发台词")
  expect(ids()).toEqual(["old", "new"])
  expect(sessions().value).toBe("old")
  expect(sessions().options[0].text).toContain(new Date(saved.updatedAt).toLocaleString(locale()))
  expect(draft().value).toBe("")
  service.TavernChat.mockResolvedValue(saved)
  await select(picker("选择角色"), "sea")
  await select(picker("选择角色"), "bird")
  expect(service.TavernChat).toHaveBeenLastCalledWith("bird", "old")
  expect(service.TavernShelf).toHaveBeenCalledTimes(1)
})

it("keeps the draft and selected chat through a branch save and regeneration", async () => {
  draft().value = "not sent"
  service.TavernChange.mockResolvedValue(chat("old", 4 * hour, "other branch"))
  await select(picker("切换分支"), "2")
  expect(ids()).toEqual(["old", "new"])
  expect(draft().value).toBe("not sent")
  document.querySelector<HTMLInputElement>("input[type=url]")!.value = "http://localhost:1234/v1"
  document.querySelector<HTMLInputElement>("input[placeholder='模型名称']")!.value = "local"
  service.TavernRegenerate.mockResolvedValue(chat("old", 2 * hour, "regenerated"))
  await click("重新生成")
  expect(ids()).toEqual(["new", "old"])
  expect(sessions().value).toBe("old")
  expect(draft().value).toBe("not sent")
  expect(service.TavernChat).toHaveBeenCalledTimes(2)
  expect(service.TavernShelf).toHaveBeenCalledTimes(1)
})

it("leaves the order and draft alone if a branch write failed", async () => {
  draft().value = "kept"
  service.TavernChange.mockRejectedValueOnce(new Error("tavern/storage"))
  await select(picker("切换分支"), "2")
  expect(ids()).toEqual(["new", "old"])
  expect(sessions().value).toBe("old")
  expect(draft().value).toBe("kept")
})

it("refreshes only after a saved book change, even after the dialog closes", async () => {
  draft().value = "kept"
  service.TavernBooks.mockResolvedValue([{ name: "Harbor", id: "guide", entries: 2, active: false }])
  await click("世界书")
  expect(service.TavernChat).toHaveBeenCalledTimes(2)
  let finish!: () => void
  service.TavernUseBook.mockImplementationOnce(() => new Promise<void>(done => (finish = done)))
  service.TavernChat.mockResolvedValueOnce({ ...chat("old", 5 * hour), title: "Lighthouse" })
  await click("启用")
  document.querySelector("dialog")!.close()
  expect(ids()).toEqual(["new", "old"])
  finish()
  await tick()
  expect(ids()).toEqual(["old", "new"])
  expect(sessions().selectedOptions[0].text).toBe("Lighthouse")
  expect(service.TavernChat).toHaveBeenCalledTimes(3)
  expect(service.TavernShelf).toHaveBeenCalledTimes(1)
  expect(draft().value).toBe("kept")
})

it("does not reopen the previous chat if a settings read returns after switching", async () => {
  service.TavernBooks.mockResolvedValue([{ name: "Harbor", id: "guide", entries: 2, active: false }])
  await click("世界书")
  let finish!: (value: ReturnType<typeof chat>) => void
  service.TavernUseBook.mockResolvedValueOnce(undefined)
  service.TavernChat.mockImplementationOnce(() => new Promise(done => (finish = done)))
  await click("启用")
  document.querySelector("dialog")!.close()
  await select(sessions(), "new")
  draft().value = "new draft"
  finish(chat("old", 6 * hour, "old reply"))
  await tick()
  expect(ids()).toEqual(["old", "new"])
  expect(sessions().value).toBe("new")
  expect(draft().value).toBe("new draft")
  expect(document.querySelector("[role=log]")!.textContent).not.toContain("old reply")
})
