// @vitest-environment jsdom
import { beforeEach, expect, it, vi } from "vitest"
import { DraftStore } from "./draftStore"
import { Chat } from "./chat"

const api = vi.hoisted(() => ({
  loadDrafts: vi.fn(),
  previewLegacyDraft: vi.fn(),
  saveDrafts: vi.fn(),
  saveLastSession: vi.fn(),
  watch: vi.fn(),
  onChat: vi.fn(),
  send: vi.fn(),
  sendWithFiles: vi.fn(),
  promptConnection: vi.fn(),
  createNewChat: vi.fn(),
}))
vi.mock("./api", () => ({ api }))

beforeEach(() => {
  vi.resetAllMocks()
  api.promptConnection.mockResolvedValue("owner")
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
    },
  )
  document.body.innerHTML = '<div id="notice"></div>'
  api.saveDrafts.mockResolvedValue(undefined)
  api.loadDrafts.mockResolvedValue({ scope: "owner", texts: [] })
})

it("edits, clears and deletion win during unlock and persist in edit order", async () => {
  let resolve!: (value: unknown) => void
  api.loadDrafts.mockReturnValue(new Promise(done => (resolve = done)))
  const restore = vi.fn()
  const drafts = new DraftStore(restore)
  drafts.change("a", "before")
  drafts.change("b", "")
  drafts.change("a", "after")
  const saved = drafts.flush()
  expect(api.saveDrafts).not.toHaveBeenCalled()
  resolve({
    scope: "current",
    texts: [
      { id: "a", text: "old" },
      { id: "b", text: "deleted" },
      { id: "c", text: "saved" },
    ],
  })
  await saved
  expect(restore).toHaveBeenCalledExactlyOnceWith("c", "saved")
  expect(api.saveDrafts).toHaveBeenCalledExactlyOnceWith("current", [
    { id: "b", text: "" },
    { id: "a", text: "after" },
  ])
})

it("does not forward pasted binary data or recognized credentials to the store", async () => {
  const drafts = new DraftStore(vi.fn())
  drafts.change("a", "文字 \ufffdPNG\0bytes")
  drafts.change("b", "password=" + "example".repeat(3))
  await drafts.flush()
  expect(api.saveDrafts).toHaveBeenCalledExactlyOnceWith("owner", [
    { id: "a", text: "文字" },
    { id: "b", text: "" },
  ])
})

it("keeps the typed invitation in the editor but clears the draft persisted for that slot", async () => {
  const chat = new Chat(vi.fn(), vi.fn(), vi.fn())
  chat.bindConnection(Promise.resolve("owner"))
  document.body.append(chat.root)
  chat.bindDrafts(true)
  const input = chat.root.querySelector("textarea")!
  const text = "来串门 https://go.chimneys.ai/f#v1.example.part"
  input.value = text
  input.dispatchEvent(new Event("input"))
  await chat.flushDrafts()
  expect(api.saveDrafts).toHaveBeenCalledExactlyOnceWith("owner", [{ id: "", text: "" }])
  expect(input.value).toBe(text)
  expect(api.send).not.toHaveBeenCalled()
})

it("does not revive a closed connection or write a temporary pairing", async () => {
  api.loadDrafts
    .mockResolvedValueOnce({ scope: "old", texts: [{ id: "", text: "do not show" }] })
    .mockResolvedValueOnce({ scope: "", texts: [] })
  const restore = vi.fn()
  const previous = new DraftStore(restore)
  previous.change("", "detached")
  previous.close()
  const guest = new DraftStore(restore)
  guest.change("", "guest draft")
  await guest.flush()
  expect(api.saveDrafts).not.toHaveBeenCalled()
  expect(restore).not.toHaveBeenCalled()
})

it("restores text only into its conversation, clearing the new-chat slot and sent draft on success", async () => {
  api.loadDrafts.mockResolvedValue({
    scope: "a",
    texts: [
      { id: "", text: "new draft" },
      { id: "old", text: "other" },
    ],
  })
  api.createNewChat.mockResolvedValue({ sessionId: "created" })
  const chat = new Chat(vi.fn(), vi.fn(), vi.fn())
  chat.bindConnection(Promise.resolve("owner"))
  document.body.append(chat.root)
  chat.bindDrafts(true)
  const input = chat.root.querySelector("textarea")!
  await vi.waitFor(() => expect(input.value).toBe("new draft"))
  input.form!.requestSubmit()
  await vi.waitFor(() =>
    expect(api.saveDrafts).toHaveBeenCalledWith("a", [
      { id: "", text: "" },
      { id: "created", text: "" },
    ]),
  )
  expect(api.saveLastSession).toHaveBeenCalledExactlyOnceWith("a", "created")
  chat.open("old")
  expect(input.value).toBe("other")
  chat.remove("old")
  await chat.flushDrafts()
  expect(api.saveDrafts).toHaveBeenLastCalledWith("a", [{ id: "old", text: "" }])
  expect(input.value).toBe("")
})

it("appends a community prompt after the restored draft, including its final newline, without submitting", async () => {
  api.loadDrafts.mockResolvedValue({ scope: "a", texts: [{ id: "", text: "Existing" }] })
  const chat = new Chat(vi.fn(), vi.fn(), vi.fn())
  chat.bindConnection(Promise.resolve("owner"))
  document.body.append(chat.root)
  chat.bindDrafts(true)
  await chat.usePrompt("Prompt\n")
  expect(chat.root.querySelector("textarea")!.value).toBe("Existing\nPrompt\n")
  expect(api.send).not.toHaveBeenCalled()
  await chat.flushDrafts()
})

it("retries a failed read only on foreground and preserves edits, deletion and edit order", async () => {
  vi.useFakeTimers()
  try {
    api.loadDrafts.mockRejectedValueOnce(new Error("locked")).mockResolvedValueOnce({
      scope: "owner",
      texts: [
        { id: "a", text: "stale" },
        { id: "b", text: "deleted" },
        { id: "c", text: "recover" },
      ],
    })
    const restore = vi.fn()
    const drafts = new DraftStore(restore)
    drafts.change("a", "first")
    drafts.change("b", "")
    drafts.change("a", "new")
    await vi.advanceTimersByTimeAsync(60000)
    expect(api.loadDrafts).toHaveBeenCalledTimes(1)
    expect(api.saveDrafts).not.toHaveBeenCalled()
    await Promise.all([drafts.resume(), drafts.resume()])
    expect(api.loadDrafts).toHaveBeenCalledTimes(2)
    expect(restore).toHaveBeenCalledExactlyOnceWith("c", "recover")
    expect(api.saveDrafts).toHaveBeenCalledExactlyOnceWith("owner", [
      { id: "b", text: "" },
      { id: "a", text: "new" },
    ])
    await drafts.resume()
    expect(api.saveDrafts).toHaveBeenCalledOnce()
    expect(api.loadDrafts).toHaveBeenCalledTimes(2)
  } finally {
    vi.useRealTimers()
  }
})

it("retains a failed batch, giving newer edits priority and never acquiring a new scope for writes", async () => {
  let reject!: (error: Error) => void
  api.saveDrafts.mockReturnValueOnce(new Promise((_, fail) => (reject = fail)))
  const drafts = new DraftStore(vi.fn())
  drafts.change("a", "old A")
  drafts.change("b", "keep")
  drafts.change("c", "old C")
  const saving = drafts.flush()
  await vi.waitFor(() => expect(api.saveDrafts).toHaveBeenCalledOnce())
  drafts.change("c", "")
  drafts.change("a", "new A")
  reject(new Error("locked"))
  await saving
  expect(api.saveDrafts).toHaveBeenCalledOnce()
  await drafts.resume()
  expect(api.loadDrafts).toHaveBeenCalledOnce()
  expect(api.saveDrafts).toHaveBeenLastCalledWith("owner", [
    { id: "b", text: "keep" },
    { id: "c", text: "" },
    { id: "a", text: "new A" },
  ])
  await drafts.flush()
  expect(api.saveDrafts).toHaveBeenCalledTimes(2)
})

it("never retries temporary connections or sends a guest edit after another connection appears", async () => {
  api.loadDrafts.mockResolvedValueOnce({ scope: "", texts: [] })
  const guest = new DraftStore(vi.fn())
  guest.change("", "temporary")
  await guest.ready
  guest.change("a", "still temporary")
  await guest.resume()
  await guest.flush()
  expect(api.loadDrafts).toHaveBeenCalledOnce()
  expect(api.saveDrafts).not.toHaveBeenCalled()
})

it("discards a late recovery and its pending edits after disconnect", async () => {
  let resolve!: (value: unknown) => void
  api.loadDrafts.mockRejectedValueOnce(new Error("locked")).mockReturnValueOnce(new Promise(ok => (resolve = ok)))
  const restore = vi.fn()
  const drafts = new DraftStore(restore)
  await drafts.ready
  drafts.change("", "old host only")
  const pending = drafts.resume()
  await vi.waitFor(() => expect(api.loadDrafts).toHaveBeenCalledTimes(2))
  drafts.close()
  resolve({ scope: "another", texts: [{ id: "x", text: "late" }] })
  await pending
  drafts.change("", "stale")
  await drafts.resume()
  await drafts.flush()
  expect(restore).not.toHaveBeenCalled()
  expect(api.loadDrafts).toHaveBeenCalledTimes(2)
  expect(api.saveDrafts).not.toHaveBeenCalled()
})

async function draftPicker() {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
  api.previewLegacyDraft.mockResolvedValue("old <script>\n")
  const chat = new Chat(vi.fn(), vi.fn(), vi.fn())
  chat.bindConnection(Promise.resolve("owner"))
  document.body.append(chat.root)
  chat.bindDrafts(true)
  const input = chat.root.querySelector("textarea")!
  const dialog = chat.importDraft("owner")
  expect(api.previewLegacyDraft).not.toHaveBeenCalled()
  dialog.querySelector<HTMLButtonElement>(".actions button")!.click()
  await vi.waitFor(() => expect(dialog.querySelector("textarea")?.value).toBe("old <script>\n"))
  expect(dialog.querySelector("script")).toBeNull()
  expect(api.previewLegacyDraft).toHaveBeenCalledExactlyOnceWith("owner", "")
  return { chat, input, dialog, confirm: dialog.querySelector<HTMLButtonElement>(".primary")! }
}

it("shows a read-only preview, then restores through normal draft editing without sending", async () => {
  const { chat, input, dialog, confirm } = await draftPicker()
  expect(input.value).toBe("")
  expect(dialog.querySelector("textarea")?.readOnly).toBe(true)
  expect(api.saveDrafts).not.toHaveBeenCalled()
  confirm.click()
  await vi.waitFor(() => expect(dialog.open).toBe(false))
  expect(input.value).toBe("old <script>\n")
  await chat.flushDrafts()
  expect(api.saveDrafts).toHaveBeenCalledExactlyOnceWith("owner", [{ id: "", text: input.value }])
  expect(api.createNewChat).not.toHaveBeenCalled()
  expect(api.send).not.toHaveBeenCalled()
})

it("never overwrites a draft restored while the picker was open", async () => {
  let loaded!: (drafts: unknown) => void
  api.loadDrafts.mockReturnValue(new Promise(done => (loaded = done)))
  const { input, dialog, confirm } = await draftPicker()
  confirm.click()
  loaded({ scope: "owner", texts: [{ id: "", text: "existing" }] })
  await vi.waitFor(() => expect(dialog.textContent).toContain("请先处理当前输入框中的草稿。"))
  expect(input.value).toBe("existing")
  expect(api.saveDrafts).not.toHaveBeenCalled()
})

it("discards the preview after a chat change while waiting for the keyring", async () => {
  let loaded!: (drafts: unknown) => void
  api.loadDrafts.mockReturnValue(new Promise(done => (loaded = done)))
  const { chat, input, dialog, confirm } = await draftPicker()
  confirm.click()
  chat.open("other")
  loaded({ scope: "owner", texts: [] })
  await vi.waitFor(() => expect(dialog.textContent).toContain("预览已失效"))
  expect(input.value).toBe("")
  expect(api.saveDrafts).not.toHaveBeenCalled()
})

it("serializes New Chat behind a pending choice and never saves a guest selection", async () => {
  let done!: () => void
  api.saveLastSession.mockReturnValueOnce(new Promise<void>(resolve => (done = resolve)))
  const store = new DraftStore(vi.fn())
  store.select("first")
  await vi.waitFor(() => expect(api.saveLastSession).toHaveBeenCalledExactlyOnceWith("owner", "first"))
  store.select("recent")
  store.select("")
  const flushed = store.flush()
  done()
  await flushed
  expect(api.saveLastSession.mock.calls).toEqual([
    ["owner", "first"],
    ["owner", ""],
  ])

  api.loadDrafts.mockResolvedValueOnce({ scope: "", texts: [] })
  const guest = new DraftStore(vi.fn())
  guest.select("other")
  await guest.flush()
  expect(api.saveLastSession).toHaveBeenCalledTimes(2)
})

it("keeps an early explicit selection across unlock without opening a late saved session", async () => {
  api.loadDrafts.mockRejectedValueOnce(new Error("locked")).mockResolvedValueOnce({
    scope: "new",
    texts: [],
    lastSessionId: "older",
  })
  const store = new DraftStore(vi.fn())
  const initial = store.startupSession
  store.select("chosen")
  await store.resume()
  expect(await initial).toBeUndefined()
  expect(api.saveLastSession).toHaveBeenCalledExactlyOnceWith("new", "chosen")
})
