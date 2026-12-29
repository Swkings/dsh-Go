// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { watchReplayOpen } from "./replayOpen"

const api = vi.hoisted(() => ({ pendingReplay: vi.fn(), resolveReplay: vi.fn(), openHosted: vi.fn() }))
const on = vi.hoisted(() => vi.fn())
vi.mock("./api", () => ({ api }))
vi.mock("@wailsio/runtime", () => ({ Events: { On: on }, System: { IsMobile: () => true } }))

let show: () => void
const wake = () => on.mock.calls[0][1]()
const prompt = () => document.querySelector<HTMLDialogElement>("dialog[open]")!
const submit = () => prompt().querySelector<HTMLButtonElement>("button.primary")!
const replay = {
  title: "Preview",
  entries: [
    { type: "command", t: 0, line: "example command" },
    { type: "reply", t: 1, text: "[link](https://example.invalid/) ![](https://example.invalid/file)" },
  ],
}

beforeEach(() => {
  vi.resetAllMocks()
  Object.defineProperty(document, "hidden", { value: false, configurable: true })
  document.body.innerHTML = '<div id="notice"></div><textarea>draft</textarea>'
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
  api.pendingReplay.mockResolvedValue("first")
  api.resolveReplay.mockResolvedValue(null)
})

afterEach(() => {
  document.removeEventListener("visibilitychange", show)
  expect(api.openHosted).not.toHaveBeenCalled()
  expect(document.querySelector("textarea")!.value).toBe("draft")
})

it("confirms a cold file open once and renders locally with no external targets", async () => {
  api.resolveReplay.mockResolvedValue(replay)
  show = watchReplayOpen(() => false)
  await vi.waitFor(() => expect(prompt()?.textContent).toContain("不会导入设置"))
  expect(on.mock.calls[0][0]).toBe("mobile:replay")
  expect(api.resolveReplay).not.toHaveBeenCalled()
  const open = submit()
  open.click()
  open.click()
  await vi.waitFor(() => expect(prompt()?.textContent).toContain("example command"))
  expect(api.resolveReplay.mock.calls).toEqual([["first", true]])
  expect(prompt().querySelector("a, img, script")).toBeNull()
  prompt().close()
  expect(api.resolveReplay).toHaveBeenCalledOnce()
})

it("waits for a preceding dialog and host switch, and discards a declined hot offer", async () => {
  let busy = true
  const editor = document.createElement("dialog")
  document.body.append(editor)
  editor.showModal()
  show = watchReplayOpen(() => busy)
  api.pendingReplay.mockResolvedValue("second")
  await wake()
  busy = false
  show()
  expect(prompt()).toBe(editor)
  expect(api.resolveReplay).not.toHaveBeenCalled()
  editor.close()
  await vi.waitFor(() => expect(submit()).toBeTruthy())
  prompt().querySelector<HTMLButtonElement>("section button")!.click()
  expect(api.resolveReplay.mock.calls).toEqual([["second", false]])
})

it("never substitutes a newer document into an earlier confirmation", async () => {
  let finish!: (value: typeof replay) => void
  const waiting = new Promise<typeof replay>(resolve => {
    finish = resolve
  })
  api.resolveReplay.mockReturnValueOnce(waiting)
  show = watchReplayOpen(() => false)
  await vi.waitFor(() => expect(submit()).toBeTruthy())
  submit().click()
  api.pendingReplay.mockResolvedValue("replacement")
  await wake()
  finish(replay)
  await waiting
  expect(prompt().textContent).not.toContain("Preview")
  expect(submit()).toBeTruthy()
  expect(api.resolveReplay).toHaveBeenCalledOnce()
  api.pendingReplay.mockResolvedValue("")
  await wake()
  expect(prompt()).toBeNull()
  expect(api.resolveReplay.mock.calls[1]).toEqual(["replacement", false])
})

it("rejects a profile without importing it or exposing an untrusted error", async () => {
  api.resolveReplay.mockRejectedValue(new Error("share/kind untrusted detail"))
  show = watchReplayOpen(() => false)
  await vi.waitFor(() => expect(submit()).toBeTruthy())
  submit().click()
  await vi.waitFor(() => expect(prompt()?.textContent).toContain("不是对话回放"))
  expect(prompt().textContent).not.toContain("untrusted")
})
