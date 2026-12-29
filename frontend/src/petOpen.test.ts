// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"

const api = vi.hoisted(() => ({
  connect: vi.fn(async () => "Test host"),
  connectLocal: vi.fn(),
  connectMobile: vi.fn(),
  disconnect: vi.fn(async () => {}),
  hasMobileEngine: async () => false,
  onChat: vi.fn(),
  onReplyVersions: vi.fn(),
  promptConnection: vi.fn(async () => "1"),
  replyVersions: vi.fn(async () => ({ forks: [], recent: [] })),
  sessions: async () => [{ sessionId: "target", title: "完整对话", updatedAt: 1 }],
  loadDrafts: async () => ({ scope: "" }),
  watch: vi.fn(),
  unwatch: vi.fn(),
  send: vi.fn(),
  create: vi.fn(),
}))
const android = vi.hoisted(() => vi.fn(() => true))
const on = vi.hoisted(() => vi.fn((_name: string, _listen: (event: { data: unknown }) => unknown) => () => {}))
// Overlay taps go straight to chat. Loading every tool here would time the whole catalogue on a cold start.
vi.mock("./tools/index", () => ({ tools: [] }))
vi.mock("./api", async original => ({ ...(await original<typeof import("./api")>()), api }))
vi.mock("@wailsio/runtime", async () => ({
  ...(await import("./ohos")),
  System: { IsMobile: () => true, IsAndroid: android },
  Events: { On: on },
}))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", async original => ({
  ...(await original<object>()),
  WatchAutoResume: async () => {},
  UnwatchAutoResume: async () => {},
}))

const listener = () => on.mock.calls.find(([name]) => name === "pet:open")?.[1]
const tap = (sessionID: unknown, connection: unknown = "1") => listener()!({ data: { connection, sessionID } })
const title = () => document.querySelector(".page-title h1")!.textContent
const host = () => document.querySelector<HTMLButtonElement>(".host-picker")!.click()

async function connect() {
  const link = document.querySelector<HTMLInputElement>(".connect-link input")!
  link.value = "local fixture"
  link.form!.requestSubmit()
  await vi.waitFor(() => expect(title()).toBe("新对话"))
}

beforeEach(() => {
  vi.resetModules()
  vi.clearAllMocks()
  api.promptConnection.mockResolvedValue("1")
  vi.stubGlobal("matchMedia", () => Object.assign(new EventTarget(), { matches: true }))
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
    },
  )
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
  localStorage.setItem("dsh-go.language", "zh")
  document.body.innerHTML = '<div id="app"></div><div id="notice"></div>'
})

afterEach(() => {
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  localStorage.clear()
  document.body.replaceChildren()
})

it("does not install the pet listener on other mobile hosts", async () => {
  android.mockReturnValueOnce(false)
  await import("./main")
  expect(listener()).toBeUndefined()
})

it("opens the last Android tap after resume and dialog close without sending or replacing the draft", async () => {
  await import("./main")
  await tap("disconnected")
  expect(api.promptConnection).not.toHaveBeenCalled()
  await connect()
  const draft = document.querySelector<HTMLTextAreaElement>(".composer textarea")!
  draft.value = "still writing"
  draft.dispatchEvent(new Event("input"))
  const hidden = vi.spyOn(document, "hidden", "get").mockReturnValue(true)
  document.dispatchEvent(new Event("visibilitychange"))
  api.promptConnection.mockClear()
  const first = tap("older")
  const latest = tap("target")
  expect(api.promptConnection).not.toHaveBeenCalled()
  host()
  const dialog = document.querySelector("dialog")!
  hidden.mockReturnValue(false)
  document.dispatchEvent(new Event("visibilitychange"))
  await first
  expect(dialog.open).toBe(true)
  expect(api.watch).not.toHaveBeenCalled()
  expect(draft.value).toBe("still writing")
  dialog.close()
  await latest
  await vi.waitFor(() => expect(title()).toBe("完整对话"))
  expect(api.watch.mock.calls.map(([id]) => id)).toEqual(["target"])
  expect(draft.value).toBe("")
  document.dispatchEvent(new KeyboardEvent("keydown", { key: "n", ctrlKey: true }))
  expect(draft.value).toBe("still writing")
  expect(api.send).not.toHaveBeenCalled()
  expect(api.create).not.toHaveBeenCalled()
  expect(api.disconnect).not.toHaveBeenCalled()
})

it("rechecks the connection when a dialog interrupts an in-flight tap", async () => {
  await import("./main")
  await connect()
  api.promptConnection.mockClear()
  const pending = tap("target")
  host()
  await new Promise(resolve => setTimeout(resolve, 0))
  expect(api.promptConnection).toHaveBeenCalledOnce()
  expect(api.watch).not.toHaveBeenCalled()
  api.promptConnection.mockResolvedValue("2")
  document.querySelector("dialog")!.close()
  await pending
  expect(api.promptConnection).toHaveBeenCalledTimes(2)
  expect(api.watch).not.toHaveBeenCalled()
  expect(title()).toBe("新对话")
})

it("ignores malformed taps, foreign connections and a delayed check from a previous host", async () => {
  await import("./main")
  await connect()
  api.promptConnection.mockClear()
  await tap(" ")
  await tap(1)
  await tap("target", 1)
  expect(api.promptConnection).not.toHaveBeenCalled()
  await tap("target", "2")
  api.promptConnection.mockRejectedValueOnce(new Error("disconnected"))
  await tap("target")
  expect(api.watch).not.toHaveBeenCalled()
  let resolve!: (value: string) => void
  api.promptConnection.mockReturnValueOnce(new Promise(done => (resolve = done)))
  const previous = tap("target")
  host()
  document.querySelector<HTMLButtonElement>("dialog button.danger")!.click()
  await tap("during-switch")
  await vi.waitFor(() => expect(document.querySelector(".connect-link input")).toBeTruthy())
  api.promptConnection.mockResolvedValue("2")
  await connect()
  resolve("1")
  await previous
  expect(title()).toBe("新对话")
  expect(api.watch).not.toHaveBeenCalled()
  expect(api.send).not.toHaveBeenCalled()
})
