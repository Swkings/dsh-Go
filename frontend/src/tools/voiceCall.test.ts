// @vitest-environment jsdom
import { afterEach, beforeAll, beforeEach, expect, it, vi } from "vitest"
import { Chat } from "../chat"
import type { ChatEvent } from "../api"
import { microphone, Utterance } from "./voiceCapture"
import { overWords } from "./voiceOverlap"

const service = vi.hoisted(() => ({
  SpeechCatalog: vi.fn(),
  SpeechVoices: vi.fn(),
  SpeechTranscribe: vi.fn(),
  SpeechSend: vi.fn(),
  SpeechCreate: vi.fn(),
  SpeechSynthesize: vi.fn(),
}))
const api = vi.hoisted(() => ({
  callPlatform: undefined as "ohos" | "ios" | undefined,
  onCallAudio: vi.fn(),
  callAudio: vi.fn(),
  watch: vi.fn(),
  unwatch: vi.fn(),
  inbox: vi.fn(async () => ({ items: [] })),
  onChat: vi.fn(),
  send: vi.fn(),
  respond: vi.fn(),
  cancel: vi.fn(),
}))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("../api", () => ({ api, subscribe: () => vi.fn(), rpc: async () => null }))
vi.mock("./voiceCapture", async importOriginal => ({
  ...(await importOriginal<typeof import("./voiceCapture")>()),
  microphone: vi.fn(),
  wave: vi.fn(async () => "silent fixture"),
}))

const target = { generation: "9/account", host: "Laptop", target: "account", voices: ["stella", "tide"] }
const input = { generation: "9", host: "Laptop", bridge: "ready" }
const mic = vi.mocked(microphone)
const enable = vi.fn()
const close = vi.fn(async () => {})
const stop = vi.fn()
const volume = vi.fn()
const disconnect = vi.fn()
let end: (() => void) | null
class Audio {
  static current: Audio
  state = "running"
  onstatechange?: () => void
  constructor() {
    Audio.current = this
  }
  resume = vi.fn(async () => {})
  suspend = vi.fn(async () => {})
  currentTime = 0
  createGain = () => ({ connect: vi.fn(), disconnect, gain: { setTargetAtTime: volume } })
  close = close
  createBuffer = () => ({ getChannelData: () => new Float32Array(1) })
  createBufferSource = () => ({
    connect: vi.fn(),
    disconnect: vi.fn(),
    stop,
    start: vi.fn(),
    set onended(value: (() => void) | null) {
      end = value
    },
  })
}

let chat: Chat
let emit: (event: ChatEvent) => void
const get = (selector: string) => document.querySelector<HTMLButtonElement>(selector)!
const notice = () => get("#notice").textContent
const began = () => get(".start-call").click()
const confirm = async () => {
  began()
  await vi.waitFor(() => expect(get(".call-dialog .primary")).not.toBeNull())
  get(".call-dialog .primary").click()
}
const start = async () => {
  await confirm()
  await vi.waitFor(() => expect(enable).toHaveBeenLastCalledWith(true))
}
function finishSpeech() {
  mic.mock.calls.at(-1)![4]([new Float32Array(320)])
}
async function send() {
  await start()
  finishSpeech()
  await vi.waitFor(() => expect(service.SpeechSend).toHaveBeenCalledOnce())
  return service.SpeechSend.mock.calls[0][4]
}
function append(role: string, text: string, seq: number, requestId?: string) {
  emit({
    type: "append",
    sessionId: "a",
    message: { role, text, seq, requestId, reasoning: "secret thought" },
  })
}
function reply(id: string, body = "text only") {
  emit({ type: "status", sessionId: "a", running: true })
  append("user", "spoken message", 2, id)
  emit({ type: "draft", sessionId: "a", message: { role: "assistant", text: "partial", seq: -1 } })
  append("tool", "private data", 3)
  append("assistant", body, 4)
  emit({ type: "status", sessionId: "a", running: false })
}

async function interruptible(body = "text only", pause = "1000") {
  began()
  await vi.waitFor(() => expect(get(".call-dialog .primary")).not.toBeNull())
  const checkbox = document.querySelector<HTMLInputElement>(".call-dialog input[type=checkbox]")!
  expect(checkbox.checked).toBe(false)
  expect(get(".call-dialog").textContent).toContain("回声")
  checkbox.click()
  get(".call-dialog").querySelectorAll("select")[2].value = pause
  get(".call-dialog .primary").click()
  await vi.waitFor(() => expect(enable).toHaveBeenLastCalledWith(true))
  finishSpeech()
  await vi.waitFor(() => expect(service.SpeechSend).toHaveBeenCalledOnce())
  expect(enable).toHaveBeenLastCalledWith(false)
  reply(service.SpeechSend.mock.calls[0][4], body)
  expect(enable).toHaveBeenLastCalledWith(false)
  await vi.waitFor(() => expect(enable).toHaveBeenLastCalledWith("playback"))
}

function speakOver(frames = 20) {
  const [, , , speech, complete] = mic.mock.calls[0]
  speech()
  expect(volume).toHaveBeenLastCalledWith(0.25, 0, expect.any(Number))
  complete(Array.from({ length: frames }, () => new Float32Array(320)))
}
function pending<T>() {
  let resolve!: (value: T) => void
  const promise = Object.assign(new Promise<T>(done => (resolve = done)), { cancel: vi.fn() })
  return { promise, resolve }
}
beforeAll(() => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
})
beforeEach(() => {
  vi.resetAllMocks()
  localStorage.clear()
  end = null
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
    },
  )
  vi.stubGlobal("AudioContext", Audio)
  vi.stubGlobal("OfflineAudioContext", Audio)
  Object.defineProperty(navigator, "mediaDevices", { value: { getUserMedia: vi.fn() }, configurable: true })
  service.SpeechCatalog.mockResolvedValue(input)
  service.SpeechVoices.mockResolvedValue(target)
  service.SpeechTranscribe.mockResolvedValue("spoken message")
  service.SpeechSend.mockResolvedValue(undefined)
  service.SpeechSynthesize.mockResolvedValue("AAA=")
  service.SpeechCreate.mockResolvedValue("new")
  mic.mockResolvedValue(enable)
  api.onChat.mockImplementation(fn => (emit = fn))
  chat = new Chat(vi.fn(), vi.fn(), vi.fn())
  chat.bindConnection(Promise.resolve("owner"))
  const notification = document.createElement("div")
  notification.id = "notice"
  document.body.replaceChildren(chat.root, notification)
  chat.open("a")
  emit({
    type: "snapshot",
    sessionId: "a",
    scope: "scope-a",
    messages: [{ role: "assistant", text: "historical reply", seq: 1 }],
  })
})
afterEach(() => {
  chat.stopCall()
  api.callPlatform = undefined
  vi.useRealTimers()
  vi.unstubAllGlobals()
  document.body.replaceChildren()
})

it("uses the Android gate's 120 ms start, 300 ms pre-roll and one second pause", () => {
  const gate = new Utterance(110)
  const frame = new Float32Array(320)
  for (let i = 0; i < 50; i++) expect(gate.push(frame, -95)).toBeUndefined()
  for (let i = 0; i < 5; i++) gate.push(frame, -20)
  expect(gate.speaking).toBe(false)
  gate.push(frame, -20)
  expect(gate.speaking).toBe(true)
  for (let i = 0; i < 49; i++) expect(gate.push(frame, -95)).toBeUndefined()
  expect(gate.push(frame, -95)).toHaveLength(66)
})

it("requires 400ms settling and 200ms above the stricter playback threshold, keeping the start after a cut", () => {
  const silence = new Float32Array(320)
  for (const aec of [true, false]) {
    const gate = new Utterance(110, 700, aec)
    gate.reset("playback")
    for (let n = 0; n < 20; n++) gate.push(silence, -20)
    expect(gate.speaking).toBe(false)
    const level = aec ? -36 : -30
    for (let n = 0; n < 15; n++) gate.push(silence, level - 1)
    for (let n = 0; n < 9; n++) gate.push(silence, level)
    expect(gate.speaking).toBe(false)
    gate.push(silence, level)
    expect(gate.speaking).toBe(true)
    gate.reset(true)
    for (let n = 0; n < 34; n++) expect(gate.push(silence, -95)).toBeUndefined()
    expect(gate.push(silence, -95)).toHaveLength(16 + 35)
    gate.reset(false)
    expect(gate.speaking).toBe(false)
  }
})

it("classifies acknowledgements, echo and standalone stop words only within overlap", () => {
  for (const text of ["", "嗯嗯，好的", "OK. I see", "…", "Text only!", "はい", "네", "sí", "ага"])
    expect(overWords(text, "text only")).toBe("continue")
  for (const text of ["等一下。", "STOP!", "Hold on", "Para", "Стоп!", "止めて", "멈춰"])
    expect(overWords(text, "")).toBe("stop")
  expect(overWords("好的，再试一次", "text only")).toBe("speech")
  expect(overWords("stop by tomorrow", "text only")).toBe("speech")
})

it("stops late permission grants without attaching a microphone", async () => {
  const original = await vi.importActual<typeof import("./voiceCapture")>("./voiceCapture")
  const postMessage = vi.fn()
  vi.stubGlobal("dshVoiceScreen", { postMessage })
  const grant = pending<MediaStream>()
  const track = { stop: vi.fn() }
  vi.mocked(navigator.mediaDevices.getUserMedia).mockReturnValue(grant.promise)
  const run = new AbortController()
  const connected = original.microphone({} as AudioContext, 30, run.signal, vi.fn(), vi.fn(), vi.fn(), 1000)
  run.abort()
  grant.resolve({ getTracks: () => [track] } as unknown as MediaStream)
  await expect(connected).rejects.toMatchObject({ name: "AbortError" })
  expect(track.stop).toHaveBeenCalledOnce()
  expect(postMessage).not.toHaveBeenCalled()
})

function androidBridge() {
  return { postMessage: vi.fn(), onmessage: null as ((event: MessageEvent<string>) => void) | null }
}

async function androidCall(bridge = androidBridge()) {
  const original = await vi.importActual<typeof import("./voiceCapture")>("./voiceCapture")
  const track = Object.assign(new EventTarget(), {
    kind: "audio",
    enabled: false,
    readyState: "live",
    muted: true,
    stop: vi.fn(),
  })
  const node = { connect: vi.fn(), disconnect: vi.fn() }
  const tap = { ...node, onaudioprocess: null as ((event: unknown) => void) | null }
  class Capture extends Audio {
    state = "running"
    sampleRate = 16000
    createMediaStreamSource = () => node
    createScriptProcessor = () => tap
  }
  vi.stubGlobal("dshVoiceScreen", bridge)
  vi.stubGlobal("AudioContext", Capture)
  vi.mocked(navigator.mediaDevices.getUserMedia).mockResolvedValue({
    getTracks: () => [track],
  } as unknown as MediaStream)
  mic.mockImplementationOnce(original.microphone)
  await confirm()
  await vi.waitFor(() => expect(track.enabled).toBe(true))
  const receive = tap.onaudioprocess!
  const frame = () => receive({ inputBuffer: { getChannelData: () => new Float32Array(1024) } })
  const watch = bridge.postMessage.mock.lastCall?.[0]
  expect(watch).toMatch(/^watch:[1-9]\d*$/)
  const cancel = new MessageEvent("message", { data: watch.replace("watch:", "cancel:") })
  return { bridge, track, frame, watch, cancel }
}

it("ends an Android call before the first frame and ignores stale cancellations on the next call", async () => {
  const first = await androidCall()
  const receive = first.bridge.onmessage!
  receive(first.cancel)
  expect(first.track.stop).toHaveBeenCalledOnce()
  expect(first.bridge.onmessage).toBeNull()
  expect(first.bridge.postMessage.mock.calls).toEqual([[first.watch], [first.watch.replace("watch:", "release:")]])

  const next = await androidCall(first.bridge)
  expect(next.watch).not.toBe(first.watch)
  receive(first.cancel)
  next.bridge.onmessage!(first.cancel)
  expect(next.track.stop).not.toHaveBeenCalled()
  next.bridge.onmessage!(next.cancel)
  expect(next.track.stop).toHaveBeenCalledOnce()
  expect(service.SpeechTranscribe).not.toHaveBeenCalled()
})

it("drops pending recognition on native pause even if the Android document stays visible", async () => {
  const task = pending<string>()
  service.SpeechTranscribe.mockReturnValue(task.promise)
  const { bridge, track, frame, cancel } = await androidCall()
  track.muted = false
  frame()
  finishSpeech()
  await vi.waitFor(() => expect(service.SpeechTranscribe).toHaveBeenCalledOnce())
  expect(document.hidden).toBe(false)
  bridge.onmessage!(cancel)
  expect(track.stop).toHaveBeenCalledOnce()
  expect(task.promise.cancel).toHaveBeenCalledOnce()
  task.resolve("must not send")
  await task.promise
  await Promise.resolve()
  expect(service.SpeechSend).not.toHaveBeenCalled()
})

it.each(["hangup", "switch", "hidden", "ended", "paused"] as const)(
  "keeps the Android screen on only after a live call frame, then releases it on %s",
  async reason => {
    const { bridge, track, frame, watch, cancel } = await androidCall()
    const { postMessage } = bridge
    frame()
    expect(postMessage.mock.calls).toEqual([[watch]])
    track.muted = false
    frame()
    frame()
    const held = watch.replace("watch:", "hold:")
    get(".voice-call button[aria-label=静音]").click()
    frame()
    expect(postMessage.mock.calls).toEqual([[watch], [held]])
    if (reason === "hangup") get(".voice-call button[aria-label=挂断]").click()
    if (reason === "switch") chat.open("other")
    if (reason === "ended") track.dispatchEvent(new Event("ended"))
    if (reason === "paused") bridge.onmessage!(cancel)
    if (reason === "hidden") {
      const hidden = vi.spyOn(document, "hidden", "get").mockReturnValue(true)
      document.dispatchEvent(new Event("visibilitychange"))
      hidden.mockRestore()
    }
    frame()
    expect(postMessage.mock.calls).toEqual([[watch], [held], [held.replace("hold:", "release:")]])
    expect(bridge.onmessage).toBeNull()
    expect(track.stop).toHaveBeenCalledOnce()
    expect(service.SpeechTranscribe).not.toHaveBeenCalled()
  },
)

it("requires consent for both services and never sends the draft", async () => {
  const draft = document.querySelector("textarea")!
  draft.value = "private draft"
  draft.dispatchEvent(new Event("input"))
  began()
  await vi.waitFor(() => expect(get(".call-dialog .primary")).not.toBeNull())
  const dialog = get(".call-dialog")
  expect(dialog.textContent).toContain("Laptop")
  expect(dialog.textContent).toContain("自动发送")
  expect(dialog.textContent).toContain("DeepSeek 账号")
  expect(dialog.textContent).not.toContain("private draft")
  expect(mic).not.toHaveBeenCalled()
  dialog.querySelectorAll("select")[1].value = "tide"
  dialog.querySelectorAll("select")[2].value = "1600"
  get(".call-dialog .primary").click()
  await vi.waitFor(() => expect(enable).toHaveBeenCalledWith(true))
  expect(mic.mock.calls[0][6]).toBe(1600)
  finishSpeech()
  expect(enable).toHaveBeenLastCalledWith(false)
  await vi.waitFor(() => expect(service.SpeechSend).toHaveBeenCalledOnce())
  expect(service.SpeechTranscribe).toHaveBeenCalledWith("9", "deepseek", "bridge", "", "silent fixture")
  const id = service.SpeechSend.mock.calls[0][4]
  expect(service.SpeechSend).toHaveBeenCalledWith("9", "a", "scope-a", "spoken message", id)
  expect(api.send).not.toHaveBeenCalled()
  reply(id)
  await vi.waitFor(() => expect(end).not.toBeNull())
  expect(service.SpeechSynthesize.mock.calls).toEqual([["9/account", "tide", "text only"]])
  expect(enable).toHaveBeenLastCalledWith(false)
  end!()
  await vi.waitFor(() => expect(enable).toHaveBeenLastCalledWith(true))
  get(".voice-call button.danger").click()
  expect(draft.value).toBe("private draft")
  expect(close).toHaveBeenCalledOnce()
  expect(mic.mock.calls[0][2].aborted).toBe(true)
})

it("waits for explicit consent and a fresh snapshot for a blank chat", async () => {
  chat.open("")
  const draft = document.querySelector("textarea")!
  draft.value = "keep this"
  draft.dispatchEvent(new Event("input"))
  began()
  await vi.waitFor(() => expect(get(".call-dialog .primary")).not.toBeNull())
  expect(get(".call-dialog").textContent).toContain("新建对话")
  expect(service.SpeechCreate).not.toHaveBeenCalled()
  get(".call-dialog .primary").click()
  await vi.waitFor(() => expect(chat.sessionID).toBe("new"))
  expect(service.SpeechCreate).toHaveBeenCalledWith("9", "")
  expect(mic).not.toHaveBeenCalled()
  emit({ type: "reset", sessionId: "new" })
  emit({ type: "snapshot", sessionId: "new", scope: "new-scope" })
  await vi.waitFor(() => expect(enable).toHaveBeenCalledWith(true))
  finishSpeech()
  await vi.waitFor(() =>
    expect(service.SpeechSend).toHaveBeenCalledWith("9", "new", "new-scope", "spoken message", expect.any(String)),
  )
  chat.open("")
  expect(draft.value).toBe("keep this")
  expect(api.cancel).not.toHaveBeenCalled()
})

it("only creates the new voice chat in the workspace shown at consent", async () => {
  chat.open("")
  chat.setWorkspace("chosen", "Project · /team/token=privateFixture")
  began()
  await vi.waitFor(() => expect(get(".call-dialog .primary")).not.toBeNull())
  expect(get(".call-dialog").textContent).toContain("工作区 · Project")
  expect(get(".call-dialog").textContent).not.toContain("privateFixture")
  expect(service.SpeechCreate).not.toHaveBeenCalled()
  chat.setWorkspace("chosen", "Project")
  get(".call-dialog .primary").click()
  await vi.waitFor(() => expect(chat.sessionID).toBe("new"))
  expect(service.SpeechCreate).toHaveBeenCalledExactlyOnceWith("9", "chosen")
  expect(mic).not.toHaveBeenCalled()
  emit({ type: "snapshot", sessionId: "new", scope: "fresh" })
  await vi.waitFor(() => expect(enable).toHaveBeenCalledWith(true))
  expect(service.SpeechSend).not.toHaveBeenCalled()
})

it("discards an open confirmation if the workspace changes, including removal", async () => {
  chat.open("")
  chat.setWorkspace("old", "Old")
  began()
  await vi.waitFor(() => expect(get(".call-dialog .primary")).not.toBeNull())
  const agree = get(".call-dialog .primary")
  chat.setWorkspace("", "")
  expect(get(".call-dialog")).toBeNull()
  agree.click()
  await Promise.resolve()
  expect(service.SpeechCreate).not.toHaveBeenCalled()
  expect(mic).not.toHaveBeenCalled()
})

it("cancels creation and ignores a late workspace result after the user selects another workspace", async () => {
  const creation = pending<string>()
  service.SpeechCreate.mockReturnValue(creation.promise)
  chat.open("")
  chat.setWorkspace("one", "Project")
  await confirm()
  await vi.waitFor(() => expect(service.SpeechCreate).toHaveBeenCalledExactlyOnceWith("9", "one"))
  chat.setWorkspace("two", "Project")
  expect(creation.promise.cancel).toHaveBeenCalledOnce()
  creation.resolve("late")
  await creation.promise
  await Promise.resolve()
  expect(chat.sessionID).toBe("")
  expect(mic).not.toHaveBeenCalled()
  expect(service.SpeechSend).not.toHaveBeenCalled()
})

it("keeps an existing call pinned to its current conversation across workspace changes", async () => {
  chat.setWorkspace("other", "Other project")
  began()
  await vi.waitFor(() => expect(get(".call-dialog .primary")).not.toBeNull())
  expect(get(".call-dialog").textContent).not.toContain("Other project")
  chat.setWorkspace("", "")
  get(".call-dialog .primary").click()
  await vi.waitFor(() => expect(enable).toHaveBeenCalledWith(true))
  chat.setWorkspace("selected", "Selected")
  finishSpeech()
  await vi.waitFor(() =>
    expect(service.SpeechSend).toHaveBeenCalledWith("9", "a", "scope-a", "spoken message", expect.any(String)),
  )
  expect(service.SpeechCreate).not.toHaveBeenCalled()
})

it("discards a muted recording even if recognition completes after unmuting", async () => {
  const task = pending<string>()
  service.SpeechTranscribe.mockReturnValue(task.promise)
  await start()
  finishSpeech()
  await vi.waitFor(() => expect(service.SpeechTranscribe).toHaveBeenCalledOnce())
  const mute = get(".voice-call button[aria-label=静音]")
  mute.click()
  expect(task.promise.cancel).toHaveBeenCalledOnce()
  expect(enable).toHaveBeenLastCalledWith(false)
  mute.click()
  expect(enable).toHaveBeenLastCalledWith(true)
  task.resolve("must not send")
  await task.promise
  await Promise.resolve()
  expect(service.SpeechSend).not.toHaveBeenCalled()
})

it("rejects a mismatch between the input and output host", async () => {
  service.SpeechVoices.mockResolvedValue({ ...target, generation: "other/account" })
  began()
  await vi.waitFor(() => expect(get(".call-dialog .problem")).not.toBeNull())
  expect(get(".call-dialog .primary")).toBeNull()
  expect(mic).not.toHaveBeenCalled()
})

it.each(["approval", "question"] as const)("requires manual action for %s", async type => {
  const id = await send()
  append("user", "spoken message", 2, id)
  emit({ type, sessionId: "a", eventId: "q", questions: [{ id: "q", question: "?" }] })
  expect(mic.mock.calls[0][2].aborted).toBe(true)
  expect(api.respond).not.toHaveBeenCalled()
  expect(notice()).toContain("手动")
  expect(get(".request-card")).not.toBeNull()
})

it.each(["different", undefined])("rejects another user's or missing request ID (%s)", async id => {
  await send()
  append("user", "spoken message", 2, id)
  append("assistant", "unrelated", 3)
  emit({ type: "status", sessionId: "a", running: false })
  expect(get(".voice-call")).toBeNull()
  expect(service.SpeechSynthesize).not.toHaveBeenCalled()
  expect(api.cancel).not.toHaveBeenCalled()
})

it("never speaks an unacknowledged reply even if it arrived first", async () => {
  const task = pending<void>()
  service.SpeechSend.mockReturnValue(task.promise)
  const id = await send()
  reply(id)
  expect(service.SpeechSynthesize).not.toHaveBeenCalled()
  chat.stopCall()
  expect(task.promise.cancel).toHaveBeenCalledOnce()
  task.resolve()
  await task.promise
  expect(service.SpeechSynthesize).not.toHaveBeenCalled()
})

it.each(["switch", "host", "language", "background", "disconnected", "reset", "snapshot"] as const)(
  "stops playback and recording on %s",
  async reason => {
    reply(await send())
    await vi.waitFor(() => expect(end).not.toBeNull())
    if (reason === "switch") chat.open("b")
    else if (reason === "host") chat.reset()
    else if (reason === "language") chat.relabel()
    else if (reason === "background") window.dispatchEvent(new Event("pagehide"))
    else emit({ type: reason, sessionId: "a" })
    expect(stop).toHaveBeenCalledOnce()
    expect(mic.mock.calls[0][2].aborted).toBe(true)
    expect(close).toHaveBeenCalledOnce()
    expect(api.cancel).not.toHaveBeenCalled()
  },
)

it("keeps the microphone off if a new conversation is superseded while being created", async () => {
  const creation = pending<string>()
  service.SpeechCreate.mockReturnValue(creation.promise)
  chat.open("")
  await confirm()
  await vi.waitFor(() => expect(service.SpeechCreate).toHaveBeenCalledOnce())
  chat.open("other")
  expect(creation.promise.cancel).toHaveBeenCalledOnce()
  creation.resolve("late")
  await creation.promise
  await Promise.resolve()
  expect(chat.sessionID).toBe("other")
  expect(mic).not.toHaveBeenCalled()
})

it("never starts a call in a subagent or while a request is pending", () => {
  emit({ type: "snapshot", sessionId: "a", scope: "s", subagent: true })
  expect(get(".start-call").hidden).toBe(true)
  began()
  expect(service.SpeechCatalog).not.toHaveBeenCalled()
  emit({ type: "snapshot", sessionId: "a", scope: "s" })
  emit({ type: "question", sessionId: "a", eventId: "q", questions: [{ id: "q", question: "?" }] })
  began()
  expect(service.SpeechCatalog).not.toHaveBeenCalled()
  expect(mic).not.toHaveBeenCalled()
})

it("listens again after a silent recognition or a tool-only reply", async () => {
  service.SpeechTranscribe.mockResolvedValueOnce(" ")
  await start()
  finishSpeech()
  await vi.waitFor(() => expect(enable).toHaveBeenLastCalledWith(true))
  expect(service.SpeechSend).not.toHaveBeenCalled()
  finishSpeech()
  await vi.waitFor(() => expect(service.SpeechSend).toHaveBeenCalledOnce())
  const id = service.SpeechSend.mock.calls[0][4]
  append("user", "spoken message", 2, id)
  append("tool", "private", 3)
  emit({ type: "status", sessionId: "a", running: false })
  expect(service.SpeechSynthesize).not.toHaveBeenCalled()
  expect(enable).toHaveBeenLastCalledWith(true)
})

it("does not retry a missing durable echo after the original 90s delivery budget", async () => {
  await start()
  vi.useFakeTimers()
  finishSpeech()
  await vi.advanceTimersByTimeAsync(90001)
  expect(service.SpeechSend).toHaveBeenCalledOnce()
  expect(get(".voice-call")).toBeNull()
  expect(notice()).toContain("避免重复")
})

it("prevents playback while canceled synthesis finishes and honors a mute through the next turn", async () => {
  const tts = pending<string>()
  service.SpeechSynthesize.mockReturnValue(tts.promise)
  reply(await send())
  await vi.waitFor(() => expect(service.SpeechSynthesize).toHaveBeenCalledOnce())
  get(".voice-call button[aria-label=静音]").click()
  get(".voice-call button[aria-label=停止朗读]").click()
  expect(tts.promise.cancel).toHaveBeenCalledOnce()
  tts.resolve("AAA=")
  await tts.promise
  await vi.waitFor(() => expect(get(".voice-call").textContent).toContain("已静音"))
  expect(enable).toHaveBeenLastCalledWith(false)
  expect(end).toBeNull()
  get(".voice-call button[aria-label=取消静音]").click()
  expect(enable).toHaveBeenLastCalledWith(true)
})

it("ends without recording when microphone permission is denied after opting into interruptions", async () => {
  mic.mockRejectedValueOnce(new DOMException("denied", "NotAllowedError"))
  began()
  await vi.waitFor(() => expect(get(".call-dialog .primary")).not.toBeNull())
  get(".call-dialog input[type=checkbox]").click()
  get(".call-dialog .primary").click()
  await vi.waitFor(() => expect(close).toHaveBeenCalledOnce())
  expect(notice()).toContain("麦克风权限")
  expect(enable).not.toHaveBeenCalled()
  expect(service.SpeechTranscribe).not.toHaveBeenCalled()
})

it("muting mid-utterance disarms the interruption timer and keeps the original reply playing", async () => {
  await interruptible()
  vi.useFakeTimers()
  mic.mock.calls[0][3]()
  get(".voice-call button[aria-label=静音]").click()
  expect(enable).toHaveBeenLastCalledWith(false)
  await vi.advanceTimersByTimeAsync(3000)
  expect(stop).not.toHaveBeenCalled()
  expect(service.SpeechTranscribe).toHaveBeenCalledOnce()
  get(".voice-call button[aria-label=取消静音]").click()
  expect(enable).toHaveBeenLastCalledWith("playback")
})

it("speaking over a reply cancels its playback and prefetch, then sends only the next utterance", async () => {
  const prefetch = pending<string>()
  service.SpeechSynthesize.mockResolvedValueOnce("AAA=").mockReturnValueOnce(prefetch.promise)
  await interruptible("A long answer. It has another part.")
  await vi.waitFor(() => expect(service.SpeechSynthesize).toHaveBeenCalledTimes(2))
  service.SpeechTranscribe.mockResolvedValueOnce("换个话题吧")
  speakOver()
  expect(enable).toHaveBeenLastCalledWith(false)
  await vi.waitFor(() => expect(service.SpeechSend).toHaveBeenCalledTimes(2))
  expect(prefetch.promise.cancel).toHaveBeenCalledOnce()
  expect(stop).toHaveBeenCalledOnce()
  expect(disconnect).toHaveBeenCalledOnce()
  expect(api.cancel).not.toHaveBeenCalled()
  const second = service.SpeechSend.mock.calls[1]
  expect(second).toEqual(["9", "a", "scope-a", "换个话题吧", expect.any(String)])
  expect(second[4]).not.toBe(service.SpeechSend.mock.calls[0][4])
  prefetch.resolve("AAA=")
  await prefetch.promise
  expect(end).toBeNull()
  append("user", "换个话题吧", 5, second[4])
  append("assistant", "new reply", 6)
  emit({ type: "status", sessionId: "a", running: false })
  await vi.waitFor(() => expect(service.SpeechSynthesize).toHaveBeenCalledTimes(3))
  expect(service.SpeechSynthesize).toHaveBeenLastCalledWith("9/account", "stella", "new reply")
  expect(enable).toHaveBeenLastCalledWith("playback")
})

it("does not send short noises, echo, failed recognition, agreement or a spoken stop over a reply", async () => {
  await interruptible()
  speakOver(15)
  expect(service.SpeechTranscribe).toHaveBeenCalledOnce()
  service.SpeechTranscribe.mockResolvedValueOnce("嗯嗯，好的")
    .mockResolvedValueOnce("Text only.")
    .mockRejectedValueOnce(new Error("speech/transcription-failed"))
    .mockResolvedValueOnce("停一下")
  for (let i = 0; i < 3; i++) {
    speakOver()
    await vi.waitFor(() => expect(volume).toHaveBeenLastCalledWith(1, 0, expect.any(Number)))
    expect(stop).not.toHaveBeenCalled()
    expect(enable).toHaveBeenLastCalledWith("playback")
  }
  speakOver()
  await vi.waitFor(() => expect(stop).toHaveBeenCalledOnce())
  expect(service.SpeechSend).toHaveBeenCalledOnce()
  expect(enable).toHaveBeenLastCalledWith(true)
  service.SpeechTranscribe.mockResolvedValueOnce("停一下")
  finishSpeech()
  await vi.waitFor(() => expect(service.SpeechSend).toHaveBeenCalledTimes(2))
  expect(service.SpeechSend.mock.calls[1][3]).toBe("停一下")
})

it.each([
  ["700", 1600],
  ["1000", 2000],
  ["1600", 2600],
] as const)("yields to sustained speech before recognition with pause %s", async (pause, delay) => {
  await interruptible("text only", pause)
  vi.useFakeTimers()
  mic.mock.calls[0][3]()
  await vi.advanceTimersByTimeAsync(delay - 1)
  expect(stop).not.toHaveBeenCalled()
  await vi.advanceTimersByTimeAsync(1)
  expect(stop).toHaveBeenCalledOnce()
  expect(enable).toHaveBeenLastCalledWith(true)
  expect(service.SpeechTranscribe).toHaveBeenCalledOnce()
  service.SpeechTranscribe.mockResolvedValueOnce("next question")
  mic.mock.calls[0][4](Array.from({ length: 110 }, () => new Float32Array(320)))
  await vi.advanceTimersByTimeAsync(0)
  expect(service.SpeechSend).toHaveBeenCalledTimes(2)
  expect(service.SpeechSend.mock.calls[1][3]).toBe("next question")
})

it("finishing playback during recognition cannot arm a second microphone turn", async () => {
  const recognition = pending<string>()
  await interruptible()
  service.SpeechTranscribe.mockReturnValueOnce(recognition.promise)
  speakOver()
  await vi.waitFor(() => expect(service.SpeechTranscribe).toHaveBeenCalledTimes(2))
  end!()
  await Promise.resolve()
  expect(enable).toHaveBeenLastCalledWith(false)
  recognition.resolve("different question")
  await vi.waitFor(() => expect(service.SpeechSend).toHaveBeenCalledTimes(2))
  expect(enable).toHaveBeenLastCalledWith(false)
})

it.each(["mute", "pause", "revoke", "background", "switch"] as const)(
  "discards recognition in progress during playback on %s",
  async reason => {
    const recognition = pending<string>()
    await interruptible()
    service.SpeechTranscribe.mockReturnValueOnce(recognition.promise)
    speakOver()
    await vi.waitFor(() => expect(service.SpeechTranscribe).toHaveBeenCalledTimes(2))
    if (reason === "mute") get(".voice-call button[aria-label=静音]").click()
    if (reason === "pause") get(".voice-call button[aria-label=暂停]").click()
    if (reason === "revoke") mic.mock.calls[0][5]()
    if (reason === "background") document.dispatchEvent(new Event("freeze"))
    if (reason === "switch") chat.open("other")
    expect(recognition.promise.cancel).toHaveBeenCalledOnce()
    expect(enable).toHaveBeenLastCalledWith(false)
    recognition.resolve("discard")
    await recognition.promise
    await Promise.resolve()
    if (reason === "mute" || reason === "pause") {
      expect(volume).toHaveBeenLastCalledWith(1, 0, expect.any(Number))
      get(
        reason === "mute" ? ".voice-call button[aria-label=取消静音]" : ".voice-call button[aria-label=继续]",
      ).click()
      await vi.waitFor(() => expect(enable).toHaveBeenLastCalledWith("playback"))
    } else {
      expect(mic.mock.calls[0][2].aborted).toBe(true)
      expect(stop).toHaveBeenCalledOnce()
    }
    expect(service.SpeechSend).toHaveBeenCalledOnce()
  },
)

it("consumes silent microphone frames locally and disconnects every node on release", async () => {
  const original = await vi.importActual<typeof import("./voiceCapture")>("./voiceCapture")
  const track = Object.assign(new EventTarget(), { enabled: true, stop: vi.fn() })
  const node = { connect: vi.fn(), disconnect: vi.fn() }
  const tap = {
    connect: vi.fn(),
    disconnect: vi.fn(),
    onaudioprocess: null as ((value: unknown) => void) | null,
  }
  const audio = { sampleRate: 48000, createScriptProcessor: () => tap, createMediaStreamSource: () => node }
  vi.mocked(navigator.mediaDevices.getUserMedia).mockResolvedValue({
    getTracks: () => [track],
  } as unknown as MediaStream)
  const run = new AbortController()
  const sendFrame = vi.fn()
  const toggle = await original.microphone(
    audio as unknown as AudioContext,
    10,
    run.signal,
    vi.fn(),
    sendFrame,
    vi.fn(),
    1000,
  )
  expect(track.enabled).toBe(false)
  toggle(true)
  expect(track.enabled).toBe(true)
  for (let i = 0; i < 80; i++)
    tap.onaudioprocess!({ inputBuffer: { getChannelData: () => new Float32Array(1024) } })
  expect(sendFrame).not.toHaveBeenCalled()
  toggle(false)
  expect(track.enabled).toBe(false)
  run.abort()
  expect(track.stop).toHaveBeenCalledOnce()
  expect(node.disconnect).toHaveBeenCalledOnce()
  expect(tap.disconnect).toHaveBeenCalledOnce()
  expect(tap.onaudioprocess).toBeNull()
})

async function nativeCall(platform: "ios" | "ohos", background: boolean) {
  api.callPlatform = platform
  const commands: string[] = []
  const remove = vi.fn()
  let receive!: (data: string) => void
  api.onCallAudio.mockImplementation(callback => {
    receive = callback
    return remove
  })
  api.callAudio.mockImplementation(async (owner, message) => {
    expect(owner).toBe("9")
    commands.push(message)
  })
  vi.stubGlobal("dshBridge", {
    send(data: string) {
      expect(data.startsWith("voice:")).toBe(true)
      commands.push(data.slice(6))
      return true
    },
  })
  began()
  await vi.waitFor(() => expect(get(".call-dialog .primary")).not.toBeNull())
  const keep = document.querySelectorAll<HTMLInputElement>(".call-dialog input[type=checkbox]")[1]
  expect(keep.checked).toBe(false)
  expect(get(".call-dialog").textContent).toContain("请返回应用挂断")
  expect(commands).toEqual([])
  if (background) keep.click()
  get(".call-dialog .primary").click()
  await vi.waitFor(() => expect(commands).toHaveLength(1))
  const [op, id] = commands[0].split(":")
  expect(op).toBe(background ? "start" : "foreground")
  expect(id).toMatch(platform === "ios" ? /^[0-9a-f]{32}$/ : /^[1-9]\d*$/)
  expect(mic).not.toHaveBeenCalled()
  receive("ready:other")
  expect(commands).toHaveLength(1)
  return { id, commands, remove, receive }
}

for (const platform of ["ios", "ohos"] as const) {
  it.each(["foreground", "pending", "background"])("%s " + platform + " checks native consent before hiding", async mode => {
    const { id, commands, receive, remove } = await nativeCall(platform, mode !== "foreground")
    if (mode !== "pending") {
      receive("ready:" + id)
      await vi.waitFor(() => expect(commands.at(-1)).toBe("listen:" + id + ":1"))
    }
    const hidden = vi.spyOn(document, "hidden", "get").mockReturnValue(true)
    try {
      document.dispatchEvent(new Event("visibilitychange"))
      if (mode === "background") {
        Audio.current.state = "suspended"
        Audio.current.onstatechange!()
        expect(get(".voice-call")).not.toBeNull()
        receive("check:" + id)
        await vi.waitFor(() => expect(commands.at(-1)).toBe("alive:" + id))
        receive("cancel:" + id)
      }
      await vi.waitFor(() => expect(commands.at(-1)).toBe("stop:" + id))
      expect(get(".voice-call")).toBeNull()
      expect(remove).toHaveBeenCalledOnce()
      receive("ready:" + id)
      expect(service.SpeechSend).not.toHaveBeenCalled()
    } finally {
      hidden.mockRestore()
    }
  })

  it(platform + " reports microphone refusal without Android notification instructions", async () => {
    const { id, commands, receive } = await nativeCall(platform, true)
    receive("denied:" + id)
    await vi.waitFor(() => expect(notice()).toContain("请检查麦克风权限"))
    await vi.waitFor(() => expect(commands.at(-1)).toBe("stop:" + id))
    expect(mic).not.toHaveBeenCalled()
  })

  it(platform + " confirms the native interval before upload and send", async () => {
    const { id, commands, receive } = await nativeCall(platform, false)
    receive("ready:" + id)
    await vi.waitFor(() => expect(commands.at(-1)).toBe("listen:" + id + ":1"))
    const block = (sample: number) => receive("pcm:" + id + ":1:" + btoa(String.fromCharCode(0, sample).repeat(1600)))
    block(64)
    block(64)
    for (let i = 0; i < 10; i++) block(0)
    await vi.waitFor(() => expect(commands.at(-1)).toBe("confirm:" + id + ":2"))
    receive("confirmed:" + id + ":1")
    expect(service.SpeechTranscribe).not.toHaveBeenCalled()
    receive("confirmed:" + id + ":2")
    await vi.waitFor(() => expect(commands.filter(c => c.startsWith("confirm:"))).toHaveLength(2))
    expect(service.SpeechTranscribe).toHaveBeenCalledOnce()
    expect(service.SpeechSend).not.toHaveBeenCalled()
    receive("confirmed:" + id + ":2")
    await vi.waitFor(() => expect(service.SpeechSend).toHaveBeenCalledOnce())
    chat.stopCall()
  })
}

it("uses the native 16 kHz interval without Web Audio resampling", async () => {
  const { wave } = await vi.importActual<typeof import("./voiceCapture")>("./voiceCapture")
  vi.stubGlobal("OfflineAudioContext", undefined)
  const frames = Array.from({ length: 15 }, () => new Float32Array(320).fill(0.5))
  const content = atob(await wave(frames, 16000, 10))
  expect(content.slice(0, 4)).toBe("RIFF")
  expect(content.length).toBe(44 + 4800 * 2)
})

async function keepCalling() {
  const bridge = { postMessage: vi.fn(), onmessage: null as ((event: MessageEvent<string>) => void) | null }
  vi.stubGlobal("dshVoiceBackground", bridge)
  began()
  await vi.waitFor(() => expect(get(".call-dialog .primary")).not.toBeNull())
  const keep = document.querySelectorAll<HTMLInputElement>(".call-dialog input[type=checkbox]")[1]
  expect(keep.checked).toBe(false)
  expect(get(".call-dialog").textContent).toContain("自动发送和朗读")
  keep.click()
  get(".call-dialog .primary").click()
  await vi.waitFor(() => expect(bridge.postMessage).toHaveBeenCalledOnce())
  expect(mic).not.toHaveBeenCalled()
  const id = bridge.postMessage.mock.calls[0][0].split(":")[1]
  const emit = (op: string) => bridge.onmessage!(new MessageEvent("message", { data: op + ":" + id }))
  return { bridge, id, emit }
}

async function recognizingAndroid() {
  const task = pending<string>()
  service.SpeechTranscribe.mockReturnValue(task.promise)
  const { bridge, id, emit } = await keepCalling()
  emit("ready")
  await vi.waitFor(() => expect(bridge.postMessage).toHaveBeenLastCalledWith("listen:" + id + ":1"))
  function block(sample: number) {
    const data = btoa(String.fromCharCode(0, sample).repeat(1600))
    bridge.onmessage!(new MessageEvent("message", { data: "pcm:" + id + ":1:" + data }))
  }
  block(64)
  block(64)
  for (let i = 0; i < 10; i++) block(0)
  await vi.waitFor(() => expect(bridge.postMessage).toHaveBeenLastCalledWith("confirm:" + id + ":2"))
  expect(service.SpeechTranscribe).not.toHaveBeenCalled()
  bridge.onmessage!(new MessageEvent("message", { data: "confirmed:" + id + ":2" }))
  await vi.waitFor(() => expect(service.SpeechTranscribe).toHaveBeenCalledOnce())
  return { task, bridge, id, emit }
}

it("discards in-flight speech on a local Android mute before the asynchronous native receipt", async () => {
  const { task, bridge, id, emit } = await recognizingAndroid()
  const button = get(".voice-call button[aria-label=静音]")
  button.click()
  expect(button.disabled).toBe(true)
  button.click()
  task.resolve("discard before the native receipt")
  await task.promise
  await Promise.resolve()
  expect(task.promise.cancel).toHaveBeenCalledOnce()
  expect(service.SpeechSend).not.toHaveBeenCalled()
  expect(bridge.postMessage).toHaveBeenCalledWith("mute:" + id)
  emit("unmuted")
  expect(button.disabled).toBe(true)
  emit("muted")
  expect(button.disabled).toBe(false)
  get(".voice-call button[aria-label=取消静音]").click()
  expect(bridge.postMessage).toHaveBeenCalledWith("unmute:" + id)
  expect(bridge.postMessage).not.toHaveBeenCalledWith("listen:" + id + ":3")
  emit("unmuted")
  expect(bridge.postMessage).toHaveBeenLastCalledWith("listen:" + id + ":3")
})

it.each(["notification mute", "notification end", "session", "tool", "freeze"] as const)(
  "drops late Android speech across %s",
  async reason => {
    const { task, bridge, id, emit } = await recognizingAndroid()
    if (reason === "notification mute") {
      emit("muted")
      emit("unmuted")
    } else if (reason === "notification end") emit("cancel")
    else if (reason === "session") chat.open("other")
    else if (reason === "tool") chat.leaveForeground()
    else document.dispatchEvent(new Event("freeze"))
    expect(task.promise.cancel).toHaveBeenCalledOnce()
    task.resolve("must not send")
    await task.promise
    await Promise.resolve()
    expect(service.SpeechSend).not.toHaveBeenCalled()
    if (reason !== "notification mute") {
      expect(bridge.postMessage).toHaveBeenLastCalledWith("stop:" + id)
      expect(bridge.onmessage).toBeNull()
    }
  },
)

it("drops an Android permission request if the page hides before native ready", async () => {
  const { bridge, id } = await keepCalling()
  const late = bridge.onmessage!
  const hidden = vi.spyOn(document, "hidden", "get").mockReturnValue(true)
  try {
    chat.hideDocument()
    document.dispatchEvent(new Event("visibilitychange"))
    late(new MessageEvent("message", { data: "ready:" + id }))
    await Promise.resolve()
    expect(bridge.postMessage).toHaveBeenLastCalledWith("stop:" + id)
    expect(bridge.onmessage).toBeNull()
    expect(get(".voice-call")).toBeNull()
  } finally {
    hidden.mockRestore()
  }
})

it("keeps only an acknowledged Android call while hidden and stops on native hangup", async () => {
  const { bridge, id, emit } = await keepCalling()
  emit("ready")
  await vi.waitFor(() => expect(bridge.postMessage).toHaveBeenLastCalledWith("listen:" + id + ":1"))
  const hidden = vi.spyOn(document, "hidden", "get").mockReturnValue(true)
  try {
    chat.hideDocument()
    document.dispatchEvent(new Event("visibilitychange"))
    emit("muted")
    expect(get(".voice-call").textContent).toContain("已静音")
    emit("unmuted")
    expect(bridge.postMessage).toHaveBeenLastCalledWith("listen:" + id + ":3")
    emit("cancel")
    expect(get(".voice-call")).toBeNull()
    expect(bridge.postMessage).toHaveBeenLastCalledWith("stop:" + id)
    expect(service.SpeechSend).not.toHaveBeenCalled()
  } finally {
    hidden.mockRestore()
  }
})

it("ends a denied Android call without opening the browser microphone", async () => {
  const { bridge, id, emit } = await keepCalling()
  emit("denied")
  await vi.waitFor(() => expect(notice()).toContain("允许麦克风和通话通知"))
  expect(bridge.postMessage).toHaveBeenLastCalledWith("stop:" + id)
  expect(mic).not.toHaveBeenCalled()
})

it.each(["ok", "cancel"] as const)(
  "checks the recording interval on Android after recognition (%s)",
  async result => {
    const { task, bridge, id, emit } = await recognizingAndroid()
    bridge.postMessage.mockClear()
    task.resolve("only when authorized")
    await vi.waitFor(() => expect(bridge.postMessage).toHaveBeenCalledWith("confirm:" + id + ":2"))
    bridge.onmessage!(new MessageEvent("message", { data: "confirmed:" + id + ":1" }))
    await Promise.resolve()
    expect(service.SpeechSend).not.toHaveBeenCalled()
    if (result === "ok") {
      bridge.onmessage!(new MessageEvent("message", { data: "confirmed:" + id + ":2" }))
      await vi.waitFor(() => expect(service.SpeechSend).toHaveBeenCalledOnce())
    } else {
      emit("cancel")
      await Promise.resolve()
      expect(service.SpeechSend).not.toHaveBeenCalled()
    }
  },
)
