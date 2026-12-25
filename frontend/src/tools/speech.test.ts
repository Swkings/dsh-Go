// @vitest-environment jsdom
import { afterEach, beforeAll, beforeEach, expect, test, vi } from "vitest"
import type { ToolContext } from "../shell"
import { speech } from "./speech"
import { openSpeechInput } from "./speechInput"
import { readWave, toWave } from "./speechMedia"

const service = vi.hoisted(() => ({
  SpeechCatalog: vi.fn(),
  SpeechFollow: vi.fn(),
  SpeechPrepare: vi.fn(),
  SpeechCancelPreparation: vi.fn(),
  SpeechConfigure: vi.fn(),
  SpeechTranscribe: vi.fn(),
}))
const events = vi.hoisted(() => ({ On: vi.fn() }))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("@wailsio/runtime", () => ({ Events: events }))
vi.mock("../api", () => ({ api: {} }))

const provider = {
  id: "local",
  location: "host-local",
  name: "SenseVoice",
  languages: ["auto", "zh"],
  downloadSources: ["https://example.org"],
  preparation: { phase: "ready" },
}
const catalog = {
  providers: [provider],
  selection: { mode: "auto", providerId: "local", language: "zh" },
  maxAudioBytes: 4194304,
  maxDurationSeconds: 120,
}
const target = { host: "Office", generation: "7", catalog, bridge: "" }
const resolve = <T>(value: T) => Object.assign(Promise.resolve(value), { cancel: vi.fn() })
const pending = <T>() => {
  let done!: (v: T) => void
  const promise = new Promise<T>(r => {
    done = r
  })
  return Object.assign(promise, { done, cancel: vi.fn() })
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
  service.SpeechCatalog.mockReturnValue(resolve(target))
})
afterEach(() => {
  document.querySelector("dialog")?.close()
  document.body.replaceChildren()
  vi.resetAllMocks()
  vi.unstubAllGlobals()
})
const click = (label: string) => {
  const button = Array.from(document.querySelectorAll("button")).find(node => node.textContent === label)
  if (!button) throw new Error("missing button " + label)
  button.click()
}
function silence() {
  return toWave(
    {
      sampleRate: 16000,
      length: 4800,
      numberOfChannels: 1,
      getChannelData: () => new Float32Array(4800),
    } as unknown as AudioBuffer,
    1,
  )
}
async function select() {
  await vi.waitFor(() => expect(document.querySelector("input[type=file]")).toBeTruthy())
  const picker = document.querySelector<HTMLInputElement>("input[type=file]")!
  const data = silence()
  Object.defineProperty(picker, "files", {
    value: [{ name: "private.wav", size: data.length, arrayBuffer: async () => data.buffer }],
  })
  picker.dispatchEvent(new Event("change"))
  await vi.waitFor(() => expect(document.body.textContent).toContain("尚未上传"))
}

test("file is never uploaded without confirmation and the result only enters the draft", async () => {
  const insert = vi.fn()
  openSpeechInput(insert)
  await select()
  expect(document.body.textContent).toContain("Office")
  expect(document.body.textContent).not.toContain("private.wav")
  expect(service.SpeechTranscribe).not.toHaveBeenCalled()
  service.SpeechTranscribe.mockReturnValue(resolve("草稿"))
  click("确认交给主机识别")
  await vi.waitFor(() => expect(insert).toHaveBeenCalledWith("草稿"))
  expect(service.SpeechTranscribe).toHaveBeenCalledWith(
    "7",
    "local",
    "host-local",
    "zh",
    expect.stringMatching(/^UklGR/),
  )
  expect(document.querySelector("dialog")).toBeNull()
})
test("the bridge requires a deliberate cloud choice, late transcription after switching drafts is discarded", async () => {
  service.SpeechCatalog.mockReturnValue(resolve({ ...target, bridge: "ready", catalog: null }))
  const insert = vi.fn()
  const close = openSpeechInput(insert)
  await vi.waitFor(() => expect(document.querySelector("select")).toBeTruthy())
  expect(document.querySelector("input")).toBeNull()
  const choice = document.querySelector("select")!
  choice.value = "0"
  choice.dispatchEvent(new Event("change"))
  await select()
  expect(document.body.textContent).toContain("可能产生费用")
  const transcription = pending<string>()
  service.SpeechTranscribe.mockReturnValue(transcription)
  click("确认交给云端识别")
  close()
  transcription.done("stale")
  await transcription
  expect(transcription.cancel).toHaveBeenCalledOnce()
  expect(insert).not.toHaveBeenCalled()
  expect(service.SpeechTranscribe).toHaveBeenCalledOnce()
})
test("16 kHz WAV intake uses both the duration and byte limit", async () => {
  const data = silence()
  expect(data.byteLength).toBe(9644)
  expect(new DataView(data.buffer).getUint32(24, true)).toBe(16000)
  const file = { size: data.byteLength, arrayBuffer: vi.fn() } as unknown as File
  await expect(readWave(file, 0.29)).rejects.toThrow("speech/too-large")
  expect(file.arrayBuffer).not.toHaveBeenCalled()
})

function mic() {
  const track = Object.assign(new EventTarget(), { stop: vi.fn() })
  const getUserMedia = vi.fn()
  const start = vi.fn()
  vi.stubGlobal("navigator", { mediaDevices: { getUserMedia } })
  vi.stubGlobal(
    "MediaRecorder",
    class {
      start = start
    },
  )
  vi.stubGlobal("AudioContext", class {})
  return { track, getUserMedia, start, stream: { getTracks: () => [track] } }
}
test("late microphone permission is released without starting capture", async () => {
  const { getUserMedia, start, track, stream } = mic()
  const permission = pending<typeof stream>()
  getUserMedia.mockReturnValue(permission)
  const close = openSpeechInput(vi.fn())
  await vi.waitFor(() => expect(document.body.textContent).toContain("开始录音"))
  expect(getUserMedia).not.toHaveBeenCalled()
  click("开始录音")
  expect(getUserMedia).toHaveBeenCalledOnce()
  close()
  permission.done(stream)
  await vi.waitFor(() => expect(track.stop).toHaveBeenCalledOnce())
  expect(start).not.toHaveBeenCalled()
  expect(service.SpeechTranscribe).not.toHaveBeenCalled()
})
test("leaving the page discards the recording and closes the microphone", async () => {
  const { getUserMedia, start, track, stream } = mic()
  getUserMedia.mockResolvedValue(stream)
  openSpeechInput(vi.fn())
  await vi.waitFor(() => expect(document.body.textContent).toContain("开始录音"))
  click("开始录音")
  await vi.waitFor(() => expect(start).toHaveBeenCalledOnce())
  window.dispatchEvent(new Event("pagehide"))
  await vi.waitFor(() => expect(track.stop).toHaveBeenCalledOnce())
  expect(service.SpeechTranscribe).not.toHaveBeenCalled()
})
test("host preparations are observed, explicitly controlled, and never retried", async () => {
  const off = vi.fn()
  events.On.mockReturnValue(off)
  const watcher = pending<void>()
  service.SpeechFollow.mockReturnValue(watcher)
  const dispose = speech.mount(document.body, {} as ToolContext)
  await vi.waitFor(() => expect(events.On).toHaveBeenCalledWith("speech:7", expect.any(Function)))
  const follow = events.On.mock.calls[0][1]
  const emit = (phase: string) =>
    follow({
      data: {
        ...catalog,
        providers: [{ ...provider, preparation: { phase, completedBytes: 4, totalBytes: 10 } }],
      },
    })
  emit("unprepared")
  document.querySelector("select")!.value = "https://example.org"
  service.SpeechPrepare.mockRejectedValue(new Error("private upstream error"))
  click("准备模型")
  await vi.waitFor(() => expect(events.On).toHaveBeenCalledTimes(2))
  expect(service.SpeechPrepare).toHaveBeenCalledWith("7", "local", "https://example.org")
  expect(service.SpeechPrepare).toHaveBeenCalledOnce()
  expect(document.body.textContent).not.toContain("private upstream")
  events.On.mock.calls[1][1]({
    data: {
      ...catalog,
      providers: [{ ...provider, preparation: { phase: "downloading", completedBytes: 4, totalBytes: 10 } }],
    },
  })
  expect(document.querySelector("progress")?.value).toBe(4)
  service.SpeechCancelPreparation.mockResolvedValue(undefined)
  click("取消准备")
  await vi.waitFor(() => expect(service.SpeechCancelPreparation).toHaveBeenCalledWith("7", "local"))
  dispose?.()
  expect(off).toHaveBeenCalled()
  expect(watcher.cancel).toHaveBeenCalled()
})
