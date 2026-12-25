// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { showRecent } from "./tavernRecent"

const recent = vi.hoisted(() => vi.fn())
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({ TavernRecent: recent }))
vi.mock("../api", () => ({ api: {} }))

const chat = { cardId: "gull", chatId: "one", updatedAt: 1000, title: "Blue", name: "Bird", preview: "<b>Sea</b>" }
const open = vi.fn()
const dialog = document.createElement("dialog")
const hit = () => dialog.querySelector<HTMLButtonElement>(".tavern-search-hit")!
const tick = () => vi.advanceTimersByTimeAsync(0)
function query() {
  let resolve!: (rows: unknown[]) => void
  const request = Object.assign(new Promise(done => (resolve = done)), { cancel: vi.fn() })
  recent.mockReturnValueOnce(request)
  return { resolve, cancel: request.cancel }
}
beforeEach(() => {
  vi.resetAllMocks()
  vi.useFakeTimers()
  dialog.replaceChildren()
  document.body.replaceChildren(dialog)
  dialog.showModal = () => {
    dialog.open = true
  }
  dialog.close = () => {
    dialog.open = false
    dialog.dispatchEvent(new Event("close"))
  }
})
afterEach(() => {
  if (dialog.open) dialog.close()
  vi.useRealTimers()
})

it("keeps the draft until the chosen conversation is confirmed", async () => {
  recent.mockResolvedValueOnce([chat])
  showRecent(dialog, true, () => false, open)
  await tick()
  expect(recent).toHaveBeenCalledExactlyOnceWith("")
  expect(hit().textContent).toContain("Bird · Blue")
  expect(hit().querySelector("b")).toBeNull()
  hit().click()
  expect(open).not.toHaveBeenCalled()
  open.mockRejectedValueOnce(new Error("tavern/chat-not-found"))
  dialog.querySelector<HTMLButtonElement>(".danger")!.click()
  await tick()
  expect(open).toHaveBeenCalledExactlyOnceWith(chat)
  expect(dialog.open).toBe(true)
  expect(dialog.textContent).toContain("找不到这段对话")
})

it("keeps the active chat and draft intact on reselection", async () => {
  recent.mockResolvedValueOnce([chat])
  showRecent(dialog, true, () => true, open)
  await tick()
  hit().click()
  expect(dialog.open).toBe(false)
  expect(open).not.toHaveBeenCalled()
})

it("discards superseded results and stops a scan after closing", async () => {
  const previous = query()
  const next = query()
  showRecent(dialog, false, () => false, open)
  const input = dialog.querySelector("input")!
  input.value = "  gull "
  input.form!.requestSubmit()
  expect(previous.cancel).toHaveBeenCalledOnce()
  expect(recent).toHaveBeenLastCalledWith("gull")
  next.resolve([chat])
  previous.resolve([])
  await tick()
  hit().click()
  await tick()
  expect(open).toHaveBeenCalledExactlyOnceWith(chat)
  const last = query()
  input.value = ""
  input.dispatchEvent(new Event("input"))
  dialog.close()
  expect(last.cancel).toHaveBeenCalledOnce()
  last.resolve([chat])
  await tick()
  expect(hit()).toBeNull()
})
