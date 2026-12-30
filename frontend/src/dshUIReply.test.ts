// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import type { ChatEvent, Message } from "./api"
import { Chat } from "./chat"
import { assistantMarkdown } from "./dshUI"
import { parseReply, replyChip, replyText, type UIReply } from "./dshUIReplyText"
import { applyLanguage, languages, tr } from "./i18n"
import { mountReplay } from "./tools/replay"

const api = vi.hoisted(() => ({
  watch: vi.fn(),
  onChat: vi.fn(),
  unwatch: vi.fn(),
  commands: vi.fn(async () => []),
  inbox: vi.fn(async (id: string) => ({ scope: id, supported: true, items: [] })),
  sendDuringTurn: vi.fn(),
  send: vi.fn(),
  respond: vi.fn(),
  stagePromptFile: vi.fn(),
  updateInbox: vi.fn(),
  cancel: vi.fn(),
}))
vi.mock("./api", () => ({ api, subscribe: () => vi.fn(), rpc: async () => null }))
vi.mock("@wailsio/runtime", () => ({ System: { IsMobile: () => false } }))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({}))

const options = {
  type: "options",
  title: "Choose\nplan",
  options: [
    { label: "A", value: "private-a", description: "Cost: 1" },
    { label: "B", value: "private-b" },
  ],
  selected: ["B"],
  id: "private-id",
}
const confirmation = { type: "confirm", title: "Ship", confirmLabel: "Deploy", cancelLabel: "Later" }
const fence = (raw: object) => "~~~dsh-ui\n" + JSON.stringify(raw) + "\n~~~"
const reply = (text: string, seq = 1): Message => ({ role: "assistant", seq, text })
const user = (text: string, seq = 2): Message => ({ role: "user", seq, text })
let chat: Chat
let emit: (event: ChatEvent) => void
const q = <T extends HTMLElement = HTMLButtonElement>(selector: string, root: ParentNode = chat.root) =>
  root.querySelector<T>(selector)!
const status = () => q(".dsh-ui-options [role=status]").textContent
const choices = () => [...chat.root.querySelectorAll<HTMLButtonElement>(".dsh-ui-choice")]
const submit = () => q(".dsh-ui-reply-submit")
function snapshot(messages: Message[], event: Partial<ChatEvent> = {}) {
  emit({ type: "snapshot", sessionId: "a", scope: "scope-a", running: false, messages, ...event })
}
async function ready(messages = [reply(fence(options))]) {
  snapshot(messages)
  await vi.waitFor(() => expect(choices()[0].disabled).toBe(false))
}
function type(input: HTMLInputElement | HTMLTextAreaElement, value: string) {
  input.value = value
  input.dispatchEvent(new Event("input"))
}
function pending() {
  let resolve!: (value: string) => void
  api.sendDuringTurn.mockReturnValueOnce(new Promise<string>(done => (resolve = done)))
  return async () => {
    resolve("queue")
    await new Promise(done => setTimeout(done, 0))
  }
}

beforeEach(() => {
  vi.clearAllMocks()
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
    },
  )
  api.onChat.mockImplementation(callback => (emit = callback))
  api.sendDuringTurn.mockResolvedValue("queue")
  chat = new Chat(vi.fn(), vi.fn(), vi.fn())
  chat.bindConnection(Promise.resolve("owner"))
  document.body.replaceChildren(chat.root)
  chat.open("a")
})
afterEach(async () => {
  vi.unstubAllGlobals()
  document.body.replaceChildren()
  await applyLanguage("zh")
})

it("only sends the visible preview after an explicit action and preserves text, quotes, pictures and files", async () => {
  await ready()
  const input = q<HTMLTextAreaElement>(".composer textarea")
  type(input, "my draft")
  q(".message.assistant .quote-message").click()
  const picker = q<HTMLInputElement>('.composer input[type="file"]')
  const image = new File([new Uint8Array([137, 80, 78, 71, 13, 10, 26, 10])], "cover.png")
  Object.defineProperty(picker, "files", { value: [image, new File(["notes"], "notes.txt")] })
  picker.dispatchEvent(new Event("change"))
  await vi.waitFor(() => expect(input.form!.textContent).toContain("notes.txt"))
  const before = input.form!.textContent
  expect(choices().map(c => c.getAttribute("aria-pressed"))).toEqual(["false", "false"])
  expect(submit().disabled).toBe(true)
  choices()[0].click()
  choices()[1].click()
  expect(choices().map(c => c.getAttribute("aria-pressed"))).toEqual(["false", "true"])
  const text = "[dsh-ui reply] Choose plan\n选择：B"
  expect(q(".dsh-ui-reply-preview").textContent).toBe(text)
  expect(submit().textContent).toBe("发送到当前对话")
  expect(api.sendDuringTurn).not.toHaveBeenCalled()
  const release = pending()
  submit().click()
  submit().click()
  expect(api.sendDuringTurn).toHaveBeenCalledExactlyOnceWith(
    "a",
    "scope-a",
    "idle",
    text,
    expect.any(String),
    [],
    [],
  )
  expect(status()).toBe("发送中")
  expect(choices().every(c => c.disabled)).toBe(true)
  await release()
  expect(status()).toBe("已回复")
  expect(input.value).toBe("my draft")
  expect(input.form!.textContent).toBe(before)
  expect(input.form!.querySelector(".quote-chip")).not.toBeNull()
  expect(api.send).not.toHaveBeenCalled()
  expect(api.updateInbox).not.toHaveBeenCalled()
  expect(api.stagePromptFile).not.toHaveBeenCalled()
  emit({ type: "append", sessionId: "a", message: user(text) })
  expect(q(".message.user .dsh-ui-reply-chip").textContent).toBe("已选择：B")
  expect(choices()[1].getAttribute("aria-pressed")).toBe("true")
})

it("keeps local selection and free text through same-scope repaint, sends in display order and omits hidden values", async () => {
  const message = reply(
    fence({ ...options, multi: "true", freetext: "Other plan", options: [...options.options, "A", "C"] }),
  )
  await ready([message])
  expect(choices()).toHaveLength(3)
  choices()[2].click()
  choices()[0].click()
  type(q<HTMLInputElement>(".dsh-ui-options input"), "  my own idea ")
  const old = submit()
  await ready([message])
  old.click()
  expect(api.sendDuringTurn).not.toHaveBeenCalled()
  expect(q<HTMLInputElement>(".dsh-ui-options input").value).toBe("  my own idea ")
  submit().click()
  const text = "[dsh-ui reply] Choose plan\n选择：A、C\n其他：my own idea"
  expect(api.sendDuringTurn.mock.calls[0][3]).toBe(text)
  emit({ type: "append", sessionId: "a", message: user(text) })
  expect(q(".dsh-ui-reply-preview").textContent).toBe("其他：my own idea")
  expect(q(".dsh-ui-reply-chip").textContent).toContain("已选择：A、C")
})

it("blocks credential-like free text, supports other-only replies, and skips inline or fenced JSON examples", async () => {
  const bare = JSON.stringify({ ...options, freetext: true })
  for (const text of ["example " + bare, "~~~json\n" + bare + "\n~~~", bare.slice(0, -1)])
    expect(assistantMarkdown(text).querySelector(".dsh-ui-choice")).toBeNull()
  await ready([reply(bare)])
  const input = q<HTMLInputElement>(".dsh-ui-options input")
  type(input, "token=example")
  expect(submit().disabled).toBe(true)
  expect(q(".dsh-ui-reply-preview").textContent).not.toContain("example")
  type(input, "Other")
  submit().click()
  expect(api.sendDuringTurn.mock.calls[0][3]).toBe("[dsh-ui reply] Choose plan\n其他：Other")
})

it.each([
  [0, "确认：Deploy"],
  [1, "取消：Later"],
] as const)("previews confirm action %s as a visible message", async (index, value) => {
  await ready([reply(JSON.stringify(confirmation))])
  choices()[index].click()
  expect(api.sendDuringTurn).not.toHaveBeenCalled()
  submit().click()
  expect(api.sendDuringTurn.mock.calls[0][3]).toBe("[dsh-ui reply] Ship\n" + value)
  expect(api.cancel).not.toHaveBeenCalled()
})

it("protects queued, unsynchronized, read-only, running, hidden and stale message targets", async () => {
  const messages = [reply(fence(options))]
  const wait = async () => {
    await new Promise(done => setTimeout(done, 0))
    expect(submit().hidden).toBe(true)
  }
  for (const block of [{ scope: "" }, { running: true }, { subagent: true }]) {
    snapshot(messages, block)
    await wait()
  }
  api.inbox.mockResolvedValueOnce({
    scope: "scope-a",
    supported: true,
    items: [{ id: "pending", text: "pending" } as never],
  })
  snapshot(messages)
  await wait()
  api.inbox.mockRejectedValueOnce(new Error("offline"))
  snapshot(messages)
  await wait()
  await ready(messages)
  choices()[0].click()
  chat.root.hidden = true
  submit().click()
  chat.root.hidden = false
  emit({ type: "question", sessionId: "a", eventId: "ask", questions: [{ id: "1", question: "?" }] })
  submit().click()
  const stale = submit()
  emit({ type: "reset", sessionId: "a" })
  stale.click()
  snapshot(messages, { scope: "replacement" })
  await vi.waitFor(() => expect(choices()[0].disabled).toBe(false))
  expect(submit().disabled).toBe(true)
  stale.click()
  choices()[0].click()
  const staleAgain = submit()
  chat.open("b")
  snapshot(messages, { sessionId: "b", scope: "new" })
  staleAgain.click()
  expect(api.sendDuringTurn).not.toHaveBeenCalled()
  expect(api.respond).not.toHaveBeenCalled()
})

it("does not transfer a late acknowledgement to an identical replacement or mishandle retry receipts", async () => {
  const messages = [reply(fence(options))]
  await ready(messages)
  const release = pending()
  choices()[1].click()
  submit().click()
  snapshot(messages, { scope: "new" })
  await release()
  expect(choices()[1].getAttribute("aria-pressed")).toBe("false")
  api.sendDuringTurn.mockRejectedValueOnce(new Error("private-failure"))
  choices()[1].click()
  submit().click()
  await vi.waitFor(() => expect(status()).toContain("未能确认回复"))
  expect(chat.root.textContent).not.toContain("private-failure")
  submit().click()
  expect(api.sendDuringTurn.mock.calls[2]).toEqual(api.sendDuringTurn.mock.calls[1])
  expect(api.sendDuringTurn.mock.calls[1][1]).toBe("new")
  expect(api.sendDuringTurn.mock.calls[0][4]).not.toBe(api.sendDuringTurn.mock.calls[1][4])
})

it("matches the first subsequent user answer, ignores tools, and expires a later assistant continuation", async () => {
  const first = reply(
    fence({ type: "stack", title: "Menu", children: [{ ...options, options: ["A、B", "C"] }, confirmation] }),
  )
  await ready([first, { role: "tool", seq: 2, text: "trace" }, reply(" ", 3)])
  emit({ type: "append", sessionId: "a", message: reply("continuation", 4) })
  expect(status()).toBe("已过期")
  snapshot([first, user("[dsh-ui reply] Menu\nSelect: A、B"), user("other", 3)])
  expect(choices()[0].getAttribute("aria-pressed")).toBe("true")
  expect(choices().every(c => c.disabled)).toBe(true)
  expect(chat.root.querySelectorAll(".dsh-ui-options")[1].textContent).toContain("已过期")
  snapshot([first, user("other"), user("[dsh-ui reply] Menu\nSelect: A、B", 3)])
  expect(status()).toBe("已过期")
  snapshot([first, user("[dsh-ui reply] mismatch\nConfirm")])
  expect(status()).toBe("已过期")
  expect(api.sendDuringTurn).not.toHaveBeenCalled()
})

it("shows answers in replay without letting a rewind answer the live chat", async () => {
  await ready()
  const host = document.createElement("div")
  document.body.append(host)
  const dispose = mountReplay(host, {
    v: 2,
    schema: 1,
    title: "Replay",
    start: "",
    assets: {},
    thinking: false,
    tools: false,
    entries: [
      { type: "reply", t: 0, text: fence(options) },
      { type: "user", t: 1, text: "[dsh-ui reply]\nSelect: A" },
    ],
  })
  expect(q(".dsh-ui-choice", host).getAttribute("aria-pressed")).toBe("true")
  expect(q(".dsh-ui-reply-chip", host).textContent).toBe("已选择：A")
  const seek = q<HTMLInputElement>("input[type=range]", host)
  seek.value = "1"
  seek.dispatchEvent(new Event("input"))
  expect(q(".dsh-ui-choice", host).disabled).toBe(true)
  expect(q(".dsh-ui-reply-submit", host).hidden).toBe(true)
  q(".dsh-ui-choice", host).click()
  expect(api.sendDuringTurn).not.toHaveBeenCalled()
  expect(submit().disabled).toBe(true)
  dispose()
})

it("round-trips native labels from all six languages independently of the current locale", async () => {
  const rows: UIReply[] = [
    { kind: "choice", title: "Plan", value: "A、C", other: "Later" },
    { kind: "form", title: "Plan", value: "A=1；B=2", other: "" },
    { kind: "confirm", title: "Plan", value: "Now", other: "" },
    { kind: "confirm", title: "Plan", value: "", other: "" },
    { kind: "cancel", title: "Plan", value: "", other: "" },
  ]
  for (const lang of Object.keys(languages)) {
    await applyLanguage(lang)
    const data = rows.map(replyText)
    await applyLanguage("zh")
    data.forEach((text, i) => expect(parseReply(text)).toEqual(rows[i]))
  }
  expect(replyChip(rows[1])).toBe(tr("已提交：{0}", "A=1；B=2"))
  expect(parseReply("[dsh-ui reply]\nConfirm\nextra words")).toBeUndefined()
})
