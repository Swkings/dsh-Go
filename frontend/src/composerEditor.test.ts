// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { Composer, Draft } from "./composer"
import { Chat } from "./chat"
import { agentChat } from "./tools/agentChat"
import { applyLanguage } from "./i18n"
import type { ChatEvent } from "./api"

const api = vi.hoisted(() => ({
  commands: vi.fn(async () => []),
  onChat: vi.fn(),
  inbox: vi.fn(async () => ({ items: [] })),
  watch: vi.fn(),
  unwatch: vi.fn(),
  send: vi.fn(),
  cancel: vi.fn(),
}))
const lookup = vi.hoisted(() => vi.fn())
vi.mock("./api", () => ({ api }))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({ References: lookup }))

beforeEach(() => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
  vi.stubGlobal("ResizeObserver", class { observe() {} })
})

afterEach(async () => {
  vi.unstubAllGlobals()
  vi.resetAllMocks()
  await applyLanguage("zh")
  document.body.replaceChildren()
})

const dialog = () => document.querySelector<HTMLDialogElement>("dialog.draft-editor[open]")
const expand = () => document.querySelector<HTMLButtonElement>(".expand-draft")!
const message = () => document.querySelector("textarea")!
function edit(text: string) {
  message().value = text
  message().dispatchEvent(new Event("input"))
}
function key(key: string, options?: KeyboardEventInit) {
  const event = new KeyboardEvent("keydown", { key, cancelable: true, bubbles: true, ...options })
  message().dispatchEvent(event)
  return event.defaultPrevented
}

function setup() {
  const edited = vi.fn()
  const command = vi.fn()
  const composer = new Composer(api.send, api.cancel, { command, edited, session: true })
  const draft = new Draft()
  document.body.append(composer.root)
  composer.fill(draft, false)
  composer.bindSession("one", "scope")
  composer.focus()
  return { draft, edited, command, composer }
}

it("edits in the existing field, preserving focus, selection direction, quote, files and input handlers", async () => {
  const { draft, edited, composer } = setup()
  composer.quote("keep")
  const input = message()
  edit("🐳 draft")
  input.setSelectionRange(1, 5, "backward")
  expand().click()
  expect(expand().getAttribute("aria-haspopup")).toBe("dialog")
  expect(dialog()?.getAttribute("aria-label")).toBe("编辑草稿")
  expect(dialog()?.querySelector("textarea")).toBe(input)
  expect(document.activeElement).toBe(input)
  expect([input.selectionStart, input.selectionEnd, input.selectionDirection]).toEqual([1, 5, "backward"])
  edit("line one\nline two")
  expect(draft.text).toBe(input.value)
  expect(edited).toHaveBeenLastCalledWith(input.value)
  const file = new File(["local"], "keep.txt")
  const paste = new Event("paste", { bubbles: true, cancelable: true })
  Object.defineProperty(paste, "clipboardData", { value: { files: [file] } })
  input.dispatchEvent(paste)
  await vi.waitFor(() => expect(draft.files[0]?.file).toBe(file))
  input.setSelectionRange(4, 12)
  await applyLanguage("en")
  composer.relabel()
  const done = dialog()!.querySelector("button")!
  expect(done.textContent).toBe("Done")
  done.focus()
  done.click()
  expect(dialog()).toBeNull()
  expect(message()).toBe(input)
  expect(document.activeElement).toBe(input)
  expect([input.selectionStart, input.selectionEnd]).toEqual([4, 12])
  expect(draft.text).toBe("line one\nline two")
  expect(draft.quote).toBe("keep")
  expect(composer.root.textContent).toContain("keep.txt")
  expect(api.send).not.toHaveBeenCalled()
})

it("blocks submit shortcuts, slash execution and reference lookups while expanded, including during a running turn", async () => {
  const { composer, command } = setup()
  composer.running(true)
  expand().click()
  edit("@private")
  edit("/new")
  for (const mod of [{}, { shiftKey: true }, { ctrlKey: true }, { metaKey: true }]) {
    expect(key("Enter", mod)).toBe(false)
  }
  composer.submitDraft()
  expect(lookup).not.toHaveBeenCalled()
  expect(api.commands).not.toHaveBeenCalled()
  expect(api.send).not.toHaveBeenCalled()
  expect(command).not.toHaveBeenCalled()
  message().dispatchEvent(new Event("compositionstart"))
  expect(key("Escape")).toBe(false)
  dialog()!.dispatchEvent(new Event("cancel", { cancelable: true }))
  expect(dialog()).not.toBeNull()
  message().dispatchEvent(new Event("compositionend"))
  expect(key("Escape")).toBe(true)
  expect(dialog()).toBeNull()
  expect(api.cancel).not.toHaveBeenCalled()
  expect(document.activeElement).toBe(message())
  expect(message().value).toBe("/new")
  edit("line")
  expect(key("Enter")).toBe(true)
  expect(api.send).toHaveBeenCalledOnce()
})

it("separates long press from attachment clicks, including a disarmed hold", () => {
  const { composer } = setup()
  const attach = composer.root.querySelector<HTMLButtonElement>(".compose-bar button")!
  const pick = vi.spyOn(composer.root.querySelector<HTMLInputElement>('input[type="file"]')!, "click")
  const press = () => {
    const event = new MouseEvent("pointerdown")
    Object.defineProperty(event, "timeStamp", { value: 0 })
    attach.dispatchEvent(event)
  }
  const release = () => {
    const event = new MouseEvent("click", { detail: 1 })
    Object.defineProperty(event, "timeStamp", { value: 550 })
    attach.dispatchEvent(event)
  }
  press()
  attach.dispatchEvent(new MouseEvent("pointermove", { clientX: 33 }))
  release()
  expect(dialog()).toBeNull()
  press()
  expect(dialog()).toBeNull()
  release()
  expect(dialog()).toBeTruthy()
  expect(pick).not.toHaveBeenCalled()
  dialog()!.dispatchEvent(new Event("cancel", { cancelable: true }))
  expect(dialog()).toBeNull()
  attach.click()
  expect(pick).toHaveBeenCalledOnce()
})

it("never restores a prior chat's selection or draft over a newly bound session", () => {
  const chat = new Chat(vi.fn(), vi.fn(), vi.fn())
  const emit = api.onChat.mock.calls[0][0] as (event: ChatEvent) => void
  document.body.append(chat.root)
  chat.open("one")
  emit({ type: "reset", sessionId: "one" })
  expect(expand().disabled).toBe(true)
  emit({ type: "snapshot", sessionId: "one", scope: "A", running: true, messages: [] })
  expand().click()
  const first = dialog()!
  edit("one's text")
  chat.open("two")
  expect(dialog()).toBeNull()
  expect(message().value).toBe("")
  emit({ type: "snapshot", sessionId: "two", scope: "B", running: false, messages: [] })
  expand().click()
  edit("two's text")
  first.dispatchEvent(new Event("close"))
  expect(dialog()).not.toBeNull()
  expect(message().value).toBe("two's text")
  chat.leaveForeground()
  expect(dialog()).toBeNull()
  chat.open("one")
  expect(message().value).toBe("one's text")
  chat.reset()
  expect(message().value).toBe("")
  expect(api.send).not.toHaveBeenCalled()
})

it("keeps the Agent draft across streaming redraws and dismisses the modal on disposal", () => {
  const agent = vi.fn()
  const view = agentChat(
    document.body,
    { key: "example", instanceId: "one", backendId: "local", events: [], capabilities: {} },
    vi.fn(),
    { agent, onAgent: vi.fn() },
    { backends: [], handoff: vi.fn(), draft: "handoff" },
  )
  expand().click()
  expect(dialog()!.querySelector("textarea")?.value).toBe("handoff")
  edit("local change")
  view.apply({ events: [], title: "updated" })
  expect(message().value).toBe("local change")
  view.dispose()
  expect(dialog()).toBeNull()
  expect(agent).not.toHaveBeenCalled()
})

it("an input method can finish composition across expansion without Esc closing the draft", () => {
  setup()
  edit("编辑草稿")
  message().dispatchEvent(new Event("compositionstart"))
  expand().click()
  expect(key("Escape")).toBe(false)
  expect(dialog()).not.toBeNull()
  message().dispatchEvent(new Event("compositionend"))
  expect(key("Escape")).toBe(true)
  expect(message().value).toBe("编辑草稿")
})

it("cancels pending suggestions before expanding and folds a draft when synchronization restarts", () => {
  const { composer } = setup()
  const cancel = vi.fn()
  lookup.mockImplementation(() => Object.assign(new Promise(() => {}), { cancel }))
  edit("@work")
  expect(lookup).toHaveBeenCalledTimes(2)
  expand().click()
  expect(cancel).toHaveBeenCalledTimes(2)
  expect(composer.references!.root.hidden).toBe(true)
  edit("@notes")
  expect(lookup).toHaveBeenCalledTimes(2)
  composer.syncing(true)
  expect(dialog()).toBeNull()
  expect(expand().disabled).toBe(true)
  expect(message().value).toBe("@notes")
  composer.syncing(false)
  expand().click()
  expect(dialog()).toBeTruthy()
})
