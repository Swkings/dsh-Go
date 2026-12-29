// @vitest-environment jsdom
import { expect, it, vi } from "vitest"
import { watchReplayOpen } from "./replayOpen"

vi.mock("@wailsio/runtime", () => import("./ohos"))

it("reviews a warm ArkWeb share as inert text and appends only after a separate confirmation", async () => {
  const frames: { id: string; args: unknown[] }[] = []
  window.dshBridge = {
    send(raw) {
      frames.push(JSON.parse(raw))
      return true
    },
  }
  Object.defineProperty(document, "hidden", { value: false, configurable: true })
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
  const append = vi.fn().mockResolvedValue("")
  const refresh = watchReplayOpen(
    () => false,
    () => ({ host: "My local host", generation: 8 }),
    append,
  )
  const respond = (index: number, result: unknown) =>
    window.dshReceive(JSON.stringify({ id: frames[index].id, result }))
  const submit = () => document.querySelector<HTMLButtonElement>("dialog[open] button.primary")!
  const ticket = "text:a2823a2e-43b2-4b33-8644-2133b4259c5f"
  const text = '<a href="https://example.invalid">链接</a>'
  try {
    respond(0, "")
    window.dshReceive(JSON.stringify({ event: "mobile:replay" }))
    respond(1, ticket)
    await vi.waitFor(() => expect(submit()?.textContent).toBe("预览文字"))
    expect(frames.map(frame => frame.args)).toEqual([[], []])
    submit().click()
    expect(frames[2].args).toEqual([ticket, true])
    respond(2, { text })
    await vi.waitFor(() => expect(document.querySelector<HTMLTextAreaElement>("dialog textarea")?.readOnly).toBe(true))
    expect(document.querySelector<HTMLTextAreaElement>("dialog textarea")?.value).toEqual(text)
    expect(document.querySelector("dialog a")).toBeNull()
    expect(document.querySelector("dialog strong")?.textContent).toBe("My local host")
    expect(append).not.toHaveBeenCalled()
    submit().click()
    await vi.waitFor(() => expect(submit()).toBeNull())
    expect(append).toHaveBeenCalledOnce()
    expect(append.mock.calls[0][0]).toBe(text)
    expect(frames).toHaveLength(3)
  } finally {
    document.removeEventListener("visibilitychange", refresh)
    delete window.dshBridge
  }
})
