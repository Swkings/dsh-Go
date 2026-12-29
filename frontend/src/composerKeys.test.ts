// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { Composer, Draft } from "./composer"
import { enterSends, setEnterSends } from "./composerKeys"

const lookups = vi.hoisted(() => ({ References: vi.fn(), commands: vi.fn() }))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => lookups)
vi.mock("./api", () => ({ api: lookups }))

function editor(session: boolean) {
  const send = vi.fn(async () => {})
  const command = vi.fn(async () => true)
  const composer = new Composer(send, vi.fn(), { session, command: session ? command : undefined })
  const draft = new Draft()
  draft.text = "draft"
  document.body.append(composer.root)
  composer.fill(draft, false)
  if (session) composer.bindSession("chat", "scope")
  composer.focus()
  const input = composer.root.querySelector("textarea")!
  function key(options: KeyboardEventInit = {}) {
    const event = new KeyboardEvent("keydown", { key: "Enter", cancelable: true, ...options })
    input.dispatchEvent(event)
    return event.defaultPrevented
  }
  return { composer, input, send, command, key }
}

beforeEach(() => {
  vi.resetAllMocks()
  lookups.References.mockImplementation(async (_, __, kind) => (kind === "file" ? [{ path: "main.ts" }] : []))
  lookups.commands.mockResolvedValue([])
})

afterEach(() => {
  localStorage.clear()
  document.body.replaceChildren()
})

it.each([true, false])("handles Enter, repeats and composition in a session or Agent editor (%s)", session => {
  const { key, input, send } = editor(session)
  expect(enterSends()).toBe(true)
  for (const options of [{ shiftKey: true }, { altKey: true }, { isComposing: true }, { keyCode: 229 }]) {
    expect(key(options)).toBe(false)
  }
  input.dispatchEvent(new Event("compositionstart"))
  expect(key({ ctrlKey: true })).toBe(false)
  input.dispatchEvent(new Event("compositionend"))
  expect(key({ repeat: true })).toBe(true)
  expect(send).not.toHaveBeenCalled()
  expect(key({ code: "NumpadEnter" })).toBe(true)
  expect(send).toHaveBeenCalledOnce()
})

it("updates the open inputs and applies the stored choice to new ones", () => {
  const main = editor(true)
  const agent = editor(false)
  setEnterSends(false)
  for (const entry of [main, agent, editor(true)]) {
    expect(entry.composer.root.querySelector(".enter-hint")?.textContent).toContain("Ctrl + Enter")
    expect(entry.key()).toBe(false)
    expect(entry.key({ shiftKey: true })).toBe(false)
    expect(entry.send).not.toHaveBeenCalled()
    expect(entry.input.value).toBe("draft")
  }
  main.composer.syncing(true)
  expect(main.key({ ctrlKey: true })).toBe(true)
  expect(main.send).not.toHaveBeenCalled()
  main.composer.syncing(false)
  expect(main.key({ ctrlKey: true })).toBe(true)
  expect(agent.key({ metaKey: true })).toBe(true)
  expect(main.send).toHaveBeenCalledOnce()
  expect(agent.send).toHaveBeenCalledOnce()
  setEnterSends(true)
  expect(main.composer.root.querySelector(".enter-hint")?.textContent).toContain("Shift + Enter")
})

it("keeps picker navigation ahead of sending and does not run a typed slash command on newline", async () => {
  setEnterSends(false)
  const { key, input, command, send } = editor(true)
  input.value = "@mai"
  input.dispatchEvent(new Event("input"))
  await vi.waitFor(() => expect(input.getAttribute("aria-activedescendant")).toBeTruthy())
  expect(key()).toBe(true)
  expect(input.value).toBe("@main.ts ")
  input.value = "/new"
  input.dispatchEvent(new Event("input"))
  expect(key()).toBe(false)
  expect(command).not.toHaveBeenCalled()
  expect(send).not.toHaveBeenCalled()
  expect(key({ ctrlKey: true })).toBe(true)
  await vi.waitFor(() => expect(command).toHaveBeenCalledOnce())
  expect(send).not.toHaveBeenCalled()
})
