// @vitest-environment jsdom
import { afterEach, beforeAll, beforeEach, expect, it, vi } from "vitest"
import { openSpeechInput } from "./speechInput"

const service = vi.hoisted(() => ({
  SpeechCatalog: vi.fn(),
  SpeechSystemGeneration: vi.fn(async () => "7"),
  SpeechDictation: vi.fn(),
}))
const events = vi.hoisted(() => ({ On: vi.fn() }))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("@wailsio/runtime", () => ({ Events: events, System: { IsIOS: () => true } }))

const get = (label: string) => [...document.querySelectorAll("button")].find(b => b.textContent === label)!
const body = () => document.body.textContent!
const output = () => document.querySelector("textarea")!
const insert = vi.fn()
const off = vi.fn()
const tick = () => vi.advanceTimersByTimeAsync(0)

function request() {
  let resolve!: (value: string) => void
  let reject!: (error: Error) => void
  const promise = new Promise<string>((ok, fail) => {
    resolve = ok
    reject = fail
  })
  return Object.assign(promise, { resolve, reject, cancel: vi.fn() })
}

let active: ReturnType<typeof request>
let emit: (event: { data: string }) => void
let close: () => void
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
  vi.useFakeTimers()
  active = request()
  events.On.mockImplementation((_name, callback) => {
    emit = callback
    return off
  })
  service.SpeechDictation.mockImplementation((_owner, _id, action, language) => {
    if (action === "probe") return Promise.resolve(language === "ja-JP" ? "apple" : "device")
    if (action === "finish") return Promise.resolve("")
    return active
  })
  close = openSpeechInput(insert)
})

afterEach(() => {
  close()
  document.body.replaceChildren()
  vi.useRealTimers()
  vi.resetAllMocks()
})

it("does not read the host catalog or start until confirmed, previews before inserting the edited final", async () => {
  await tick()
  expect(body()).toContain("音频不会上传")
  expect(service.SpeechCatalog).not.toHaveBeenCalled()
  expect(service.SpeechDictation).toHaveBeenCalledOnce()
  const id = service.SpeechDictation.mock.calls[0][1]
  expect(service.SpeechDictation).toHaveBeenCalledWith("7", id, "probe", "zh-CN")
  get("开始本机听写").click()
  expect(service.SpeechDictation).toHaveBeenLastCalledWith("7", id, "device", "zh-CN")
  expect(events.On).toHaveBeenCalledWith("dictation:" + id, expect.any(Function))
  expect(get("停止").disabled).toBe(true)
  emit({ data: "" })
  emit({ data: "临时文字" })
  expect(output().value).toBe("临时文字")
  expect(output().readOnly).toBe(true)
  get("停止").click()
  expect(service.SpeechDictation).toHaveBeenLastCalledWith("7", id, "finish", "zh-CN")
  active.resolve("最终结果")
  await tick()
  expect(off).toHaveBeenCalledOnce()
  emit({ data: "stale" })
  expect(output().value).toBe("最终结果")
  expect(insert).not.toHaveBeenCalled()
  output().value = "编辑后"
  get("加入草稿").click()
  await tick()
  expect(insert).toHaveBeenCalledExactlyOnceWith("编辑后")
  expect(service.SpeechCatalog).not.toHaveBeenCalled()
  expect(document.querySelector("dialog")).toBeNull()
})

it("Apple receives no audio automatically, including when a previously probed language changes", async () => {
  await tick()
  const old = get("开始本机听写")
  const select = document.querySelector("select")!
  select.value = "ja-JP"
  select.dispatchEvent(new Event("change"))
  old.click()
  await tick()
  expect(body()).toContain("音频会发送给 Apple")
  expect(get("开始本机听写")).toBeUndefined()
  expect(service.SpeechDictation.mock.calls.map(c => c[2])).toEqual(["probe", "probe"])
  get("同意并开始 Apple 听写").click()
  expect(service.SpeechDictation).toHaveBeenLastCalledWith("7", expect.any(String), "apple", "ja-JP")
  active.reject(new Error("speech/dictation-denied"))
  await tick()
  expect(body()).toContain("未获语音识别授权")
  expect(service.SpeechCatalog).not.toHaveBeenCalled()
  expect(insert).not.toHaveBeenCalled()
})

it.each(["cancel", "pagehide", "hidden", "draft"])("releases on %s and ignores a late transcript", async reason => {
  await tick()
  get("开始本机听写").click()
  emit({ data: "private" })
  if (reason === "cancel") get("取消").click()
  if (reason === "pagehide") window.dispatchEvent(new Event("pagehide"))
  if (reason === "hidden") {
    const hidden = vi.spyOn(document, "hidden", "get").mockReturnValue(true)
    document.dispatchEvent(new Event("visibilitychange"))
    hidden.mockRestore()
  }
  if (reason === "draft") close()
  active.resolve("private")
  await tick()
  expect(active.cancel).toHaveBeenCalledOnce()
  expect(off).toHaveBeenCalledOnce()
  expect(document.querySelector("dialog")).toBeNull()
  expect(insert).not.toHaveBeenCalled()
})

it("rejects a host change during review without sending or inserting", async () => {
  await tick()
  get("开始本机听写").click()
  active.resolve("private")
  await tick()
  service.SpeechSystemGeneration.mockResolvedValue("8")
  get("加入草稿").click()
  await tick()
  expect(body()).toContain("主机或识别服务已更换")
  expect(output().value).toBe("")
  expect(service.SpeechCatalog).not.toHaveBeenCalled()
  expect(insert).not.toHaveBeenCalled()
})

it("opens host recognition only on request and transfers disposal to that dialog", async () => {
  await tick()
  const catalog = request()
  service.SpeechCatalog.mockReturnValue(catalog)
  get("改用主机识别…").click()
  expect(service.SpeechCatalog).toHaveBeenCalledOnce()
  close()
  expect(catalog.cancel).toHaveBeenCalledOnce()
  expect(document.querySelector("dialog")).toBeNull()
})
