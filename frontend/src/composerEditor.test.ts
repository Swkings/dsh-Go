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
vi.mock("./api", () => ({ api, subscribe: () => vi.fn(), rpc: async () => null }))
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
function key(key: string, options?: KeyboardEventInit, timeStamp?: number) {
  const event = new KeyboardEvent("keydown", { key, cancelable: true, bubbles: true, ...options })
  if (timeStamp !== undefined) Object.defineProperty(event, "timeStamp", { value: timeStamp })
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
  chat.bindConnection(Promise.resolve("owner"))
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

it("requires two separate Esc presses within 500 ms and ignores holds and an in-flight stop", () => {
  const { composer } = setup()
  expect(key("Escape")).toBe(false)
  composer.running(true)
  edit("unsent")
  const escape = (ms: number, repeat = false) => key("Escape", { repeat }, ms)
  expect(escape(0)).toBe(true)
  escape(200, true)
  expect(escape(600)).toBe(true)
  expect(api.cancel).not.toHaveBeenCalled()
  expect(escape(900)).toBe(true)
  escape(950)
  escape(980)
  expect(api.cancel).toHaveBeenCalledOnce()
  expect(message().value).toBe("unsent")
  expect(document.activeElement).toBe(message())
  expect(api.send).not.toHaveBeenCalled()
})

it("disarms Esc on other keys, blur, composition, suggestions, full-screen editing and synchronization", () => {
  const { composer } = setup()
  composer.running(true)
  key("Escape")
  key("ArrowLeft")
  key("Escape")
  message().blur()
  composer.focus()
  key("Escape")
  message().dispatchEvent(new Event("compositionstart"))
  message().dispatchEvent(new Event("compositionend"))
  key("Escape")
  expect(key("Escape", { isComposing: true })).toBe(false)
  key("Escape")
  lookup.mockImplementation(() => Object.assign(new Promise(() => {}), { cancel: vi.fn() }))
  edit("@work")
  expect(key("Escape")).toBe(true)
  expect(composer.references!.root.hidden).toBe(true)
  edit("draft")
  key("Escape")
  expand().click()
  key("Escape")
  expect(dialog()).toBeNull()
  key("Escape")
  composer.syncing(true)
  key("Escape")
  composer.syncing(false)
  key("Escape")
  expect(api.cancel).not.toHaveBeenCalled()
})

it("never carries an Esc press to another chat, subscription or turn", () => {
  const chat = new Chat(vi.fn(), vi.fn(), vi.fn())
  chat.bindConnection(Promise.resolve("owner"))
  const emit = api.onChat.mock.calls[0][0] as (event: ChatEvent) => void
  document.body.append(chat.root)
  chat.open("one")
  emit({ type: "snapshot", sessionId: "one", scope: "A", running: true })
  key("Escape")
  chat.open("two")
  emit({ type: "snapshot", sessionId: "two", scope: "B", running: true })
  key("Escape")
  emit({ type: "snapshot", sessionId: "two", scope: "C", running: true })
  key("Escape")
  emit({ type: "status", sessionId: "two", scope: "C", running: false })
  emit({ type: "status", sessionId: "two", scope: "C", running: true })
  key("Escape", {}, 100)
  expect(api.cancel).not.toHaveBeenCalled()
  key("Escape", {}, 600)
  expect(api.cancel).toHaveBeenCalledExactlyOnceWith("two", "C")
})

it("pairs Esc across Agent stream updates only for the same active turn", async () => {
  const agent = vi.fn().mockResolvedValue({})
  const frame = { key: "example", instanceId: "one", backendId: "local", events: [], capabilities: {} }
  const view = agentChat(
    document.body,
    { ...frame, activeTurn: { turnToken: 6 } },
    vi.fn(),
    { agent, onAgent: vi.fn() },
    { backends: [], handoff: vi.fn(), draft: "handoff" },
  )
  const notice = document.createElement("div")
  notice.id = "notice"
  document.body.append(notice)
  key("Escape")
  const next = { ...frame, activeTurn: { turnToken: 7 } }
  view.apply(next)
  key("Escape")
  expect(agent).not.toHaveBeenCalled()
  view.apply({ ...next, events: [{ type: "assistant.delta", attemptId: "1", delta: { kind: "text", text: "ok" } }] })
  key("Escape")
  expect(agent).toHaveBeenCalledExactlyOnceWith("cancel", {
    key: frame.key,
    target: { instanceId: "one", turnToken: 7 },
  })
  await Promise.resolve()
  expect(message().value).toBe("handoff")
  view.dispose()
})

it.each(["切换会话", "切回原会话", "同名会话重连", "更换快照", "下一轮"])("%s后旧回执不干扰当前停止", async change => {
  const chat = new Chat(vi.fn(), vi.fn(), vi.fn())
  chat.bindConnection(Promise.resolve("owner"))
  const emit = api.onChat.mock.calls[0][0] as (event: ChatEvent) => void
  const notice = document.createElement("div")
  notice.id = "notice"
  document.body.append(chat.root, notice)
  const stop = () => chat.root.querySelector<HTMLButtonElement>(".compose-bar [title=停止生成]")!
  const snapshot = (sessionId: string, scope: string) =>
    emit({ type: "snapshot", sessionId, scope, running: true })
  let failFirst!: (reason: Error) => void
  let failSecond!: (reason: Error) => void
  api.cancel
    .mockReturnValueOnce(new Promise((_, reject) => (failFirst = reject)))
    .mockReturnValueOnce(new Promise((_, reject) => (failSecond = reject)))
  chat.open("one")
  snapshot("one", "A")
  stop().click()
  emit({ type: "status", sessionId: "one", scope: "A", running: true })
  stop().click()
  expect(api.cancel).toHaveBeenCalledOnce()
  expect(stop().disabled).toBe(true)
  const id = change === "切换会话" ? "two" : "one"
  const scope = change === "下一轮" ? "A" : "B"
  if (change === "同名会话重连") chat.reset()
  if (change === "切回原会话") chat.open("two")
  chat.open(id)
  if (change === "下一轮") {
    emit({ type: "status", sessionId: id, scope, running: false })
    emit({ type: "status", sessionId: id, scope, running: true })
  } else snapshot(id, scope)
  expect(stop().disabled).toBe(false)
  edit("未发送")
  stop().click()
  expect(api.cancel).toHaveBeenNthCalledWith(1, "one", "A")
  expect(api.cancel).toHaveBeenNthCalledWith(2, id, scope)
  failFirst(new Error("old failure"))
  await Promise.resolve()
  expect(notice.textContent).toBe("")
  expect(stop().disabled).toBe(true)
  failSecond(new Error("current failure"))
  await vi.waitFor(() => expect(stop().disabled).toBe(false))
  expect(notice.textContent).toBe("current failure")
  expect(message().value).toBe("未发送")
  expect(api.send).not.toHaveBeenCalled()
})

it("重新同步期间旧的停止意图不能抵达新会话", () => {
  const chat = new Chat(vi.fn(), vi.fn(), vi.fn())
  chat.bindConnection(Promise.resolve("owner"))
  const emit = api.onChat.mock.calls[0][0] as (event: ChatEvent) => void
  document.body.append(chat.root)
  chat.open("one")
  emit({ type: "snapshot", sessionId: "one", scope: "A", running: true })
  const stop = chat.root.querySelector<HTMLButtonElement>(".compose-bar [title=停止生成]")!
  emit({ type: "reset", sessionId: "one" })
  stop.click()
  expect(api.cancel).not.toHaveBeenCalled()
})
