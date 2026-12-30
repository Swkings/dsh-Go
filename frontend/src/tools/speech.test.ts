// @vitest-environment jsdom
import { afterEach, beforeAll, beforeEach, expect, test, vi } from "vitest"
import type { ToolContext } from "../shell"
import { speech } from "./speech"
import { openSpeechInput } from "./speechInput"
import { readWave, toWave } from "./speechMedia"

const service = vi.hoisted(() => ({
  SpeechCatalog: vi.fn(),
  SpeechSystemGeneration: vi.fn(async () => "7"),
  SpeechFollow: vi.fn(),
  SpeechPrepare: vi.fn(),
  SpeechCancelPreparation: vi.fn(),
  SpeechConfigure: vi.fn(),
  SpeechTranscribe: vi.fn(),
  SpeechRecording: vi.fn(),
  SpeechTranscribeRecording: vi.fn(),
}))
const events = vi.hoisted(() => ({ On: vi.fn() }))
const system = vi.hoisted(() => ({ IsIOS: vi.fn(() => false) }))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("@wailsio/runtime", () => ({ Events: events, System: system }))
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
  vi.unstubAllEnvs()
  vi.useRealTimers()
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

test.each(["test", "ohos"])("WAV requires confirmation and enters only the draft in %s", async mode => {
  vi.stubEnv("MODE", mode)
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
  expect(service.SpeechRecording).not.toHaveBeenCalled()
  expect(service.SpeechTranscribeRecording).not.toHaveBeenCalled()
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

const tick = () => vi.advanceTimersByTimeAsync(0)
async function nativeInput(ios = false) {
  if (ios) system.IsIOS.mockReturnValue(true)
  else vi.stubEnv("MODE", "ohos")
  vi.useFakeTimers()
  service.SpeechRecording.mockImplementation((_generation, _id, action) => resolve(action === "stop" ? 32044 : 0))
  const insert = vi.fn()
  const close = openSpeechInput(insert)
  if (ios) click("改用主机识别…")
  await tick()
  expect(service.SpeechRecording).not.toHaveBeenCalled()
  return { insert, close }
}

test.each(["iOS", "ArkWeb"])("%s waits for native consent, limits duration, then confirms the cloud destination before consuming the id", async platform => {
  service.SpeechCatalog.mockReturnValue(resolve({ ...target, bridge: "ready", catalog: null }))
  const { insert } = await nativeInput(platform === "iOS")
  const choice = document.querySelector("select")!
  expect(choice.value).toBe("")
  choice.value = "0"
  choice.dispatchEvent(new Event("change"))
  const permission = pending<number>()
  service.SpeechRecording.mockReturnValueOnce(permission)
  click("开始录音")
  const id = service.SpeechRecording.mock.calls[0][1]
  expect(id).toMatch(/^[\da-f-]{36}$/)
  expect(service.SpeechRecording).toHaveBeenCalledExactlyOnceWith("7", id, "start", 117)
  await vi.advanceTimersByTimeAsync(120000)
  expect(document.body.textContent).toContain("等待麦克风授权")
  expect(service.SpeechRecording).toHaveBeenCalledOnce()
  permission.done(0)
  await tick()
  expect(document.body.textContent).toContain("剩余 117 秒")
  await vi.advanceTimersByTimeAsync(117000)
  expect(service.SpeechRecording).toHaveBeenLastCalledWith("7", id, "stop", 0)
  expect(document.body.textContent).toContain("1.0 秒，尚未上传")
  expect(document.body.textContent).toContain("可能产生费用")
  expect(document.body.textContent).not.toContain(id)
  expect(service.SpeechTranscribeRecording).not.toHaveBeenCalled()
  service.SpeechTranscribeRecording.mockReturnValue(resolve("识别草稿"))
  click("确认交给云端识别")
  await tick()
  expect(service.SpeechTranscribeRecording).toHaveBeenCalledExactlyOnceWith("7", "deepseek", "bridge", "", id)
  expect(service.SpeechTranscribe).not.toHaveBeenCalled()
  expect(insert).toHaveBeenCalledExactlyOnceWith("识别草稿")
  expect(service.SpeechRecording).toHaveBeenCalledTimes(2)
})

test.each(["iOS", "ArkWeb"])("%s discards without upload, uses a fresh id and cancels an unconfirmed clip on background", async platform => {
  const { getUserMedia } = mic()
  await nativeInput(platform === "iOS")
  for (const action of ["discard", "hide"]) {
    click("开始录音")
    const id = service.SpeechRecording.mock.calls.at(-1)![1]
    await tick()
    click("停止录音")
    await tick()
    expect(service.SpeechRecording).toHaveBeenLastCalledWith("7", id, "stop", 0)
    const stale = document.querySelector<HTMLButtonElement>("dialog .primary")!
    if (action === "discard") {
      click("丢弃")
    } else {
      expect(id).not.toBe(service.SpeechRecording.mock.calls[0][1])
      vi.spyOn(document, "hidden", "get").mockReturnValueOnce(true)
      document.dispatchEvent(new Event("visibilitychange"))
      expect(document.querySelector("dialog")).toBeNull()
      vi.restoreAllMocks()
    }
    stale.click()
    expect(service.SpeechRecording).toHaveBeenLastCalledWith("7", id, "cancel", 0)
    expect(service.SpeechTranscribeRecording).not.toHaveBeenCalled()
  }
  expect(getUserMedia).not.toHaveBeenCalled()
})

test.each(["start", "record", "stop", "upload"])("ArkWeb releases %s and ignores late replies", async phase => {
  const { insert, close } = await nativeInput()
  const call = pending<number>()
  const upload = pending<string>()
  if (phase === "start") service.SpeechRecording.mockReturnValueOnce(call)
  click("开始录音")
  const id = service.SpeechRecording.mock.calls[0][1]
  await tick()
  if (phase === "stop") service.SpeechRecording.mockReturnValueOnce(call)
  if (phase === "stop" || phase === "upload") {
    click("停止录音")
    await tick()
  }
  if (phase === "upload") {
    service.SpeechTranscribeRecording.mockReturnValue(upload)
    click("确认交给主机识别")
    expect(service.SpeechTranscribeRecording).toHaveBeenCalledExactlyOnceWith("7", "local", "host-local", "zh", id)
    click("停止等待")
    expect(upload.cancel).toHaveBeenCalledOnce()
  } else if (phase === "stop") close()
  else if (phase === "start") click("取消")
  else window.dispatchEvent(new Event("pagehide"))
  if (phase === "stop" || phase === "start") expect(call.cancel).toHaveBeenCalledOnce()
  call.done(32044)
  upload.done("stale")
  await vi.advanceTimersByTimeAsync(180000)
  expect(service.SpeechRecording).toHaveBeenLastCalledWith("7", id, "cancel", 0)
  expect(service.SpeechTranscribeRecording).toHaveBeenCalledTimes(phase === "upload" ? 1 : 0)
  expect(service.SpeechTranscribe).not.toHaveBeenCalled()
  expect(insert).not.toHaveBeenCalled()
  expect(document.querySelector("dialog")).toBeNull()
})

test("ArkWeb maps denied permission to the existing explanation and keeps WAV available", async () => {
  await nativeInput()
  service.SpeechRecording.mockRejectedValueOnce(new Error("speech/permission-denied"))
  click("开始录音")
  await tick()
  expect(document.body.textContent).toContain("没有麦克风权限")
  expect(document.querySelector("input[type=file]")).not.toBeNull()
  expect(service.SpeechTranscribeRecording).not.toHaveBeenCalled()
})

test("ArkWeb releases an unconsumed recording on host change instead of retrying transcription", async () => {
  await nativeInput()
  click("开始录音")
  const id = service.SpeechRecording.mock.calls[0][1]
  await tick()
  click("停止录音")
  await tick()
  service.SpeechTranscribeRecording.mockRejectedValue(new Error("speech/target-changed"))
  click("确认交给主机识别")
  await tick()
  expect(service.SpeechRecording).toHaveBeenLastCalledWith("7", id, "cancel", 0)
  expect(service.SpeechTranscribeRecording).toHaveBeenCalledOnce()
  expect(document.body.textContent).toContain("主机或识别服务已更换")
})

test("ArkWeb retains WAV only when the host allows less than one second", async () => {
  service.SpeechCatalog.mockReturnValue(resolve({ ...target, catalog: { ...catalog, maxAudioBytes: 16044 } }))
  await nativeInput()
  expect(document.body.textContent).not.toContain("开始录音")
  expect(document.body.textContent).toContain("最长 0.5 秒")
  expect(document.querySelector("input[type=file]")).not.toBeNull()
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
