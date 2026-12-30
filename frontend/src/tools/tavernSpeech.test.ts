// @vitest-environment jsdom
import { beforeAll, expect, test, vi } from "vitest"
import type { ToolContext } from "../shell"
import { tavern } from "./tavern"

const service = vi.hoisted(() => ({
  Live2D: vi.fn(),
  TavernPersonas: vi.fn(async () => ({ personas: [], defaultPersonaId: "" })),
  TavernShelf: vi.fn(),
  TavernChat: vi.fn(),
  SpeechReadSystem: vi.fn(),
  SpeechSystemGeneration: vi.fn(async () => "0"),
  SpeechVoices: vi.fn(),
  SpeechSynthesize: vi.fn(),
}))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("../api", () => ({ api: { hasSystemVoice: true } }))
vi.mock("@wailsio/runtime", () => ({ Events: {}, System: { IsMobile: () => true, IsIOS: () => true } }))

beforeAll(() => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
})

test("offline iOS tavern reads only the displayed character text and stops on chat change or unmount", async () => {
  const root = document.createElement("section")
  document.body.append(root)
  const chats = [{ id: "a", updatedAt: 1 }, { id: "b", updatedAt: 2 }]
  service.TavernShelf.mockResolvedValue([{ card: { id: "card", name: "Bird" }, chats }])
  service.TavernChat.mockImplementation(async (_owner, id) => ({
    id,
    user: "User",
    messages: [
      { role: "user", content: "question" },
      { role: "assistant", content: "narration" },
      { role: "assistant", content: "hidden" },
      { role: "assistant", content: "internal" },
    ],
    branches: [
      { node: 1 }, { node: 2, narrator: true }, { node: 3, display: "" },
      { node: 4, display: "[expression:shy] **Hello** [friend](https://example.invalid)" },
    ],
  }))
  const dispose = tavern.mount(root, {} as ToolContext)
  const read = async () => {
    await vi.waitFor(() => expect(root.querySelectorAll(".read-aloud")).toHaveLength(1))
    root.querySelector<HTMLButtonElement>(".tavern-branches .read-aloud")!.click()
    await vi.waitFor(() => expect(document.querySelector(".read-dialog .primary")).not.toBeNull())
    const dialog = document.querySelector(".read-dialog")!
    expect(dialog.textContent).not.toMatch(/expression|private|question|internal|hidden|example|narration|DeepSeek/)
    const cancel = vi.fn()
    service.SpeechReadSystem.mockReturnValueOnce(Object.assign(new Promise(() => {}), { cancel }))
    dialog.querySelector<HTMLButtonElement>(".primary")!.click()
    expect(service.SpeechReadSystem).toHaveBeenLastCalledWith("0", "zh-CN", "Hello friend")
    return cancel
  }
  const first = await read()
  const sessions = root.querySelector<HTMLSelectElement>('[aria-label="选择酒馆对话"]')!
  sessions.value = "b"
  sessions.dispatchEvent(new Event("change"))
  expect(first).toHaveBeenCalledOnce()
  const last = await read()
  if (dispose) dispose()
  expect(last).toHaveBeenCalledOnce()
  expect(service.SpeechVoices).not.toHaveBeenCalled()
  expect(service.SpeechSynthesize).not.toHaveBeenCalled()
  root.remove()
})
