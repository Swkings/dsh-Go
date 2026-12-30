// @vitest-environment jsdom
import { afterEach, beforeEach, expect, test, vi } from "vitest"
import { Connect, DecodeReplay, Watch } from "../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { Call, CancellablePromise, Create, Events, System } from "./ohos"
import { applyLanguage, languages } from "./i18n"
import { replayError } from "./replayReview"
import { errorText } from "./ui"
import { recordOnDevice } from "./tools/speechRecording"

vi.mock("@wailsio/runtime", () => import("./ohos"))

const frames: { id: string; method: number; args: unknown[] }[] = []
const receive = (frame: object) => window.dshReceive(JSON.stringify(frame))

beforeEach(() => {
  frames.length = 0
  window.dshBridge = {
    send(raw) {
      frames.push(JSON.parse(raw))
      return true
    },
  }
})

afterEach(() => {
  delete window.dshBridge
})

test("generated bindings preserve arguments and resolve out of order", async () => {
  expect(System.IsMobile()).toBe(true)
  expect(Create.Array(Create.Any)([3])).toEqual([3])
  const data = "</script>\n测试😀"
  const first = DecodeReplay(data)
  const second = Watch("conversation", 1, "current")
  expect(first).toBeInstanceOf(CancellablePromise)
  expect(frames[0]).toEqual({
    id: expect.stringMatching(/^[a-f0-9]{32}$/),
    method: expect.any(Number),
    args: [data],
  })
  expect(frames[1].id).not.toBe(frames[0].id)
  expect(frames[1].args).toEqual(["conversation", 1, "current"])
  receive({ id: frames[1].id, result: null })
  receive({ id: frames[0].id, result: { title: data } })
  await expect(first).resolves.toEqual({ title: data })
  await expect(second).resolves.toBeNull()
})

test("login and transport errors follow all six languages and preserve stable codes", async () => {
  const texts = new Set<string>()
  for (const language of Object.keys(languages)) {
    await applyLanguage(language)
    const invalid = errorText(new Error("dsh/invalid-login"))
    expect(invalid).toContain("dsh web")
    expect(invalid).toContain("dsh/invalid-login")
    texts.add(invalid)
    const unavailable = new Error("ohos/bridge-unavailable")
    expect(replayError(unavailable)).toEqual(errorText(unavailable))
    expect(replayError(unavailable)).toContain("ohos/bridge-unavailable")
  }
  expect(texts.size).toBe(Object.keys(languages).length)
  await applyLanguage("zh")
})

test("synchronous replies and native errors use the same request id", async () => {
  window.dshBridge = {
    send(raw) {
      receive({ id: JSON.parse(raw).id, result: null, error: "dsh/bad-url" })
      return true
    },
  }
  await expect(Connect("invalid")).rejects.toThrow("dsh/bad-url")
})

test("a rejected, missing or throwing bridge fails without leaking parameters", async () => {
  window.dshBridge = { send: () => false }
  await expect(Connect("invalid")).rejects.toThrow(/^ohos\/bridge-unavailable$/)
  window.dshBridge = {
    send(raw) {
      throw new Error(raw)
    },
  }
  await expect(Connect("invalid")).rejects.toThrow(/^ohos\/bridge-unavailable$/)
  delete window.dshBridge
  await expect(Connect("invalid")).rejects.toThrow(/^ohos\/bridge-unavailable$/)
})

test("abort and pagehide cancel each pending request once and ignore late frames", async () => {
  const first = Call.ByID(4000000000)
  const next = Call.ByID(10)
  const errors = [first, next].map(p => p.catch(e => e.name))
  const controller = new AbortController()
  first.cancelOn(controller.signal)
  controller.abort()
  await first.cancel()
  receive({ id: frames[0].id, error: "late" })
  window.dispatchEvent(new Event("pagehide"))
  expect(await Promise.all(errors)).toEqual(["CancelError", "CancelError"])
  expect(frames.slice(2)).toEqual([{ cancel: frames[0].id }, { cancel: frames[1].id }])
})

test("native recording cancels the pending request and releases its own capture through the generated binding", async () => {
  const owner = new AbortController()
  const started = vi.fn()
  const error = vi.fn()
  const capture = recordOnDevice("9", 35, owner.signal, started, error)
  const id = frames[0].args[1]
  expect(frames[0].args).toEqual(["9", id, "start", 35])
  owner.abort()
  await expect(capture).rejects.toHaveProperty("name", "CancelError")
  expect(frames).toContainEqual({ cancel: frames[0].id })
  const release = frames.find(frame => frame.args?.[2] === "cancel")!
  expect(release.args).toEqual(["9", id, "cancel", 0])
  receive({ id: release.id, result: 0 })
  receive({ id: frames[0].id, result: 0 })
  expect(started).not.toHaveBeenCalled()
  expect(error).not.toHaveBeenCalled()
})

test("listeners are independent and malformed frames are never evaluated", async () => {
  const first = vi.fn(),
    second = vi.fn()
  const off = Events.On("chat", first)
  const stop = Events.On("chat", second)
  off()
  const event = { event: "chat", data: { text: "こんにちは" } }
  receive(event)
  stop()
  receive(event)
  expect(first).not.toHaveBeenCalled()
  expect(second).toHaveBeenCalledExactlyOnceWith({ name: event.event, data: event.data })
  const pending = Call.ByID(42)
  window.dshReceive("window.dshBridge = null")
  expect(window.dshBridge).toBeDefined()
  receive({ id: frames[0].id })
  await expect(pending).rejects.toThrow("ohos/invalid-response")
})

test("a failed reply rejects only its own call, without replay", async () => {
  const first = Call.ByID(1)
  const second = Call.ByID(2)
  receive({ id: frames[0].id, error: "ohos/encoding" })
  await expect(first).rejects.toThrow(/^ohos\/encoding$/)
  receive({ id: frames[1].id, result: "another response" })
  await expect(second).resolves.toBe("another response")
  expect(frames).toHaveLength(2)
})

test("a lost channel rejects all outstanding calls and ignores late events until a new document opens", async () => {
  const previous = window.dshReceive
  vi.resetModules()
  const runtime = await import("./ohos")
  const unavailable = vi.fn()
  const event = vi.fn()
  window.addEventListener("dsh:ohos-unavailable", unavailable)
  try {
    runtime.Events.On("chat", event)
    const first = runtime.Call.ByID(1)
    const second = runtime.Call.ByID(2)
    receive({ error: "ohos/bridge-unavailable" })
    receive({ error: "ohos/bridge-unavailable" })
    receive({ event: "chat", data: {} })
    receive({ id: frames[0].id, result: "late" })
    for (const pending of [first, second, runtime.Call.ByID(3)])
      await expect(pending).rejects.toThrow(/^ohos\/bridge-unavailable$/)
    expect(unavailable).toHaveBeenCalledOnce()
    expect(event).not.toHaveBeenCalled()
    expect(frames).toHaveLength(2)
  } finally {
    window.removeEventListener("dsh:ohos-unavailable", unavailable)
    window.dshReceive = previous
  }
})
