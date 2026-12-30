// @vitest-environment jsdom
import { beforeAll, beforeEach, afterEach, expect, it, vi } from "vitest"
import type { ChatEvent } from "../api"
import { Chat } from "../chat"
import { speechPieces } from "./speechText"

const ios = vi.hoisted(() => vi.fn(() => false))
const service = vi.hoisted(() => ({
  SpeechVoices: vi.fn(),
  SpeechSynthesize: vi.fn(),
  SpeechReadSystem: vi.fn(),
  SpeechSystemGeneration: vi.fn(async () => "7"),
}))
const api = vi.hoisted(() => ({
  get callPlatform() {
    if (import.meta.env.MODE === "ohos" && window.dshBridge) return "ohos"
    return ios() ? "ios" : undefined
  },
  get hasSystemVoice() {
    return ios()
  },
  watch: vi.fn(),
  inbox: vi.fn(async () => ({ items: [] })),
  onChat: vi.fn(),
  send: vi.fn(),
}))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("../api", () => ({ api, subscribe: () => vi.fn(), rpc: async () => null }))

class Source {
  start = vi.fn()
  stop = vi.fn()
  connect = vi.fn()
  disconnect = vi.fn()
  onended: (() => void) | null = null
}
class FakeOutput {
  sources: Source[] = []
  resume = vi.fn(async () => {})
  suspend = vi.fn(async () => {})
  close = vi.fn(async () => {})
  createBuffer = vi.fn(() => ({ getChannelData: () => new Float32Array(1) }))
  createBufferSource() {
    const source = new Source()
    this.sources.push(source)
    return source
  }
}

const target = { generation: "7/account", host: "Workstation", target: "account", voices: ["stella", "tide"] }
function pending<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>(done => {
    resolve = done
  })
  return { promise, resolve, cancel: vi.fn() }
}
const get = (selector: string) => document.querySelector<HTMLButtonElement>(selector)!
let chat: Chat
let emit: (event: ChatEvent) => void
let output: FakeOutput
const confirm = async () => {
  get(".read-aloud").click()
  await vi.waitFor(() => expect(get(".read-dialog .primary")).not.toBeNull())
  get(".read-dialog .primary").click()
}

function history(text = "朗读之前先确认。") {
  emit({
    type: "snapshot",
    sessionId: "a",
    messages: [
      { role: "user", text: "private question", seq: 1 },
      { role: "tool", text: "private tool", seq: 2 },
      { role: "assistant", text, reasoning: "private reasoning", seq: 3 },
    ],
  })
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
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
    },
  )
  vi.stubGlobal(
    "AudioContext",
    class extends FakeOutput {
      constructor() {
        super()
        output = this
      }
    },
  )
  service.SpeechVoices.mockResolvedValue(target)
  service.SpeechSynthesize.mockResolvedValue("AAA=")
  api.onChat.mockImplementation(fn => (emit = fn))
  chat = new Chat(vi.fn(), vi.fn(), vi.fn())
  chat.bindConnection(Promise.resolve("owner"))
  const notice = document.createElement("div")
  notice.id = "notice"
  document.body.replaceChildren(chat.root, notice)
  chat.open("a")
  history()
})
afterEach(() => {
  chat.stopReading()
  vi.unstubAllGlobals()
  vi.unstubAllEnvs()
  document.body.replaceChildren()
})

it("ArkWeb offers native calls without a browser microphone or audio resampler", () => {
  vi.stubEnv("MODE", "ohos")
  vi.stubGlobal("dshBridge", { send: vi.fn() })
  vi.stubGlobal("navigator", {})
  vi.stubGlobal("OfflineAudioContext", undefined)
  chat = new Chat(vi.fn(), vi.fn(), vi.fn())
  chat.bindConnection(Promise.resolve("owner"))
  document.body.replaceChildren(chat.root)
  chat.open("a")
  history()
  expect(get(".start-call")).not.toBeNull()
})

it("ArkWeb without a native bridge offers dictation and playback but no browser call", async () => {
  vi.stubEnv("MODE", "ohos")
  vi.stubGlobal("OfflineAudioContext", class {})
  vi.stubGlobal("navigator", { mediaDevices: { getUserMedia: vi.fn() } })
  chat = new Chat(vi.fn(), vi.fn(), vi.fn())
  chat.bindConnection(Promise.resolve("owner"))
  document.body.replaceChildren(chat.root)
  chat.open("a")
  history()
  expect(get('.composer [aria-label="语音输入"]')).not.toBeNull()
  expect(get(".start-call")).toBeNull()
  get(".read-aloud").click()
  await vi.waitFor(() => expect(get(".read-dialog .primary")).not.toBeNull())
  expect(service.SpeechSynthesize).not.toHaveBeenCalled()
  get(".read-dialog .primary").click()
  expect(output.resume).toHaveBeenCalledOnce()
  await vi.waitFor(() => expect(output.sources).toHaveLength(1))
  window.dispatchEvent(new Event("pagehide"))
  expect(output.close).toHaveBeenCalledOnce()
  expect(output.sources[0].stop).toHaveBeenCalledOnce()
})

it("keeps spoken words and drops tables, code, app notes, addresses and images", () => {
  const raw = [
    "## 结果",
    "",
    "先看**重点**：[文档](https://example.invalid/doc) 写得很清楚。",
    "",
    "```dart",
    "print('private');",
    "```",
    "",
    "| 列 | 值 |",
    "| --- | --- |",
    "| a | 1 |",
    "",
    "![图](x.png)",
    "- 第一条",
    "- 第二条 `inline` 也读",
    "",
    "$$private$$",
    "<dsh-note>private</dsh-note>",
    "https://example.invalid/path",
  ].join("\n")
  const words = speechPieces(raw).join("")
  expect(words).toContain("先看重点：文档 写得很清楚。")
  expect(words).toContain("第二条 inline 也读")
  expect(words).not.toMatch(/private|example|文档\]|\*\*|图|\||#/)
  expect(speechPieces("```\ncode\n```")).toEqual([])
  expect(speechPieces("……！？")).toEqual([])
})

it("groups long replies, preserves decimal punctuation and never splits a surrogate pair", () => {
  expect(speechPieces("好的，这周末北京以晴为主，周六最高二十度")[0]).toBe("好的，这周末北京以晴为主，")
  expect(speechPieces("这次门票价格是1,000元，3:30开门")[0]).toBe("这次门票价格是1,000元，")
  const raw = "字".repeat(299) + "😀" + "文".repeat(450)
  const parts = speechPieces(raw)
  expect(parts.join("")).toBe(raw)
  expect(parts[0]).toHaveLength(299)
  expect(parts.every(p => p.length <= 300)).toBe(true)
})

it("confirms only a masked final reply, a named host and the selected voice", async () => {
  history("看[文档](https://example.invalid) token=private")
  emit({ type: "draft", sessionId: "a", message: { role: "assistant", text: "private stream", seq: 4 } })
  expect(document.querySelectorAll(".read-aloud")).toHaveLength(1)
  get(".read-aloud").click()
  await vi.waitFor(() => expect(get(".read-dialog .primary")).not.toBeNull())
  const dialog = get(".read-dialog")
  expect(dialog.textContent).toContain("Workstation")
  expect(dialog.textContent).toContain("DeepSeek 账号")
  expect(dialog.textContent).not.toMatch(/private|example/)
  const select = dialog.querySelector("select")!
  expect(select.value).toBe("stella")
  select.value = "tide"
  expect(service.SpeechSynthesize).not.toHaveBeenCalled()
  get(".read-dialog .primary").click()
  await vi.waitFor(() => expect(output.sources).toHaveLength(1))
  expect(service.SpeechSynthesize).toHaveBeenCalledExactlyOnceWith("7/account", "tide", "看文档 token=••••••")
  expect(output.createBuffer).toHaveBeenCalledWith(1, 1, 24000)
  output.sources[0].onended!()
  expect(output.close).toHaveBeenCalledOnce()
  expect(get(".read-player").hidden).toBe(true)
  service.SpeechVoices.mockResolvedValue({ ...target, generation: "7/api-key", target: "api-key" })
  get(".read-aloud").click()
  await vi.waitFor(() => expect(get(".read-dialog").textContent).toContain("API 密钥"))
  expect(get(".read-dialog").querySelector("select")!.value).toBe("tide")
  get(".read-dialog header button").click()
  expect(service.SpeechSynthesize).toHaveBeenCalledOnce()
})

it("prefetches one piece, waits for playback, pauses, resumes and releases on stop", async () => {
  history("长".repeat(920))
  await confirm()
  await vi.waitFor(() => expect(service.SpeechSynthesize).toHaveBeenCalledTimes(2))
  expect(output.sources).toHaveLength(1)
  get('.read-player [aria-label="暂停"]').click()
  await vi.waitFor(() => expect(output.suspend).toHaveBeenCalledOnce())
  get('.read-player [aria-label="继续"]').click()
  await vi.waitFor(() => expect(output.resume).toHaveBeenCalledTimes(2))
  output.sources[0].onended!()
  await vi.waitFor(() => expect(service.SpeechSynthesize).toHaveBeenCalledTimes(3))
  expect(output.sources).toHaveLength(2)
  expect(output.sources[0].disconnect).toHaveBeenCalledOnce()
  get('.read-player [aria-label="停止朗读"]').click()
  expect(output.sources[1].stop).toHaveBeenCalledOnce()
  expect(output.close).toHaveBeenCalledOnce()
  expect(get(".read-aloud").title).toBe("朗读")
})

it("rejects an unavailable voice, a missing credential and code-only messages without submitting text", async () => {
  for (const kind of ["unavailable", "sign-in-required"]) {
    service.SpeechVoices.mockResolvedValue({ ...target, target: kind, voices: [] })
    get(".read-aloud").click()
    await vi.waitFor(() => expect(get(".read-dialog").textContent).toMatch(/暂不支持朗读|登录 DeepSeek/))
    expect(get(".read-dialog .primary")).toBeNull()
    get(".read-dialog header button").click()
  }
  history("```\ncode\n```")
  get(".read-aloud").click()
  expect(get("#notice").textContent).toContain("没有可以朗读的文字")
  expect(service.SpeechSynthesize).not.toHaveBeenCalled()
})

it("cancels the pending target and ignores its late response", async () => {
  const read = pending<typeof target>()
  service.SpeechVoices.mockReturnValue(Object.assign(read.promise, { cancel: read.cancel }))
  get(".read-aloud").click()
  chat.open("b")
  read.resolve(target)
  await read.promise
  expect(read.cancel).toHaveBeenCalledOnce()
  expect(document.querySelector("dialog")).toBeNull()
  expect(service.SpeechSynthesize).not.toHaveBeenCalled()
})

it.each(["chat", "host", "language", "page", "reset", "send", "same"])(
  "releases outstanding synthesis on %s",
  async reason => {
    const read = pending<string>()
    service.SpeechSynthesize.mockReturnValue(Object.assign(read.promise, { cancel: read.cancel }))
    await confirm()
    await vi.waitFor(() => expect(service.SpeechSynthesize).toHaveBeenCalledOnce())
    if (reason === "chat") chat.open("b")
    if (reason === "host") chat.reset()
    if (reason === "language") chat.relabel()
    if (reason === "page") window.dispatchEvent(new Event("pagehide"))
    if (reason === "reset") emit({ type: "reset", sessionId: "a" })
    if (reason === "same") get(".read-aloud").click()
    if (reason === "send") {
      const text = document.querySelector("textarea")!
      text.value = "新消息"
      text.dispatchEvent(new Event("input"))
      get('button[type="submit"]').click()
    }
    expect(read.cancel).toHaveBeenCalledOnce()
    expect(output.close).toHaveBeenCalledOnce()
    read.resolve("AAA=")
    await read.promise
    expect(output.sources).toHaveLength(0)
    expect(get(".read-player").hidden).toBe(true)
  },
)

it("discards a changed target and malformed response before playing", async () => {
  service.SpeechSynthesize.mockRejectedValueOnce(new Error("speech/target-changed"))
  await confirm()
  await vi.waitFor(() => expect(get("#notice").textContent).toContain("请重新确认"))
  expect(output.sources).toHaveLength(0)
  service.SpeechSynthesize.mockResolvedValueOnce("AA==")
  await confirm()
  await vi.waitFor(() => expect(get("#notice").textContent).toContain("无法播放"))
  expect(output.sources).toHaveLength(0)
})

it("reads only the confirmed masked reply on iOS without Web Audio or a host request", async () => {
  ios.mockReturnValue(true)
  vi.stubGlobal("AudioContext", undefined)
  history("看[文档](https://example.invalid) token=private")
  get(".read-aloud").click()
  await vi.waitFor(() => expect(get(".read-dialog .primary")).not.toBeNull())
  const dialog = get(".read-dialog")
  expect(dialog.textContent).toContain("不会发送给主机或云服务")
  expect(dialog.textContent).not.toMatch(/private|example|Workstation|DeepSeek/)
  expect(service.SpeechReadSystem).not.toHaveBeenCalled()
  const select = dialog.querySelector("select")!
  expect([...select.options].map(o => o.value)).toEqual(["zh-CN", "en-US", "ja-JP", "es-ES", "ko-KR", "ru-RU"])
  select.value = "ja-JP"
  service.SpeechReadSystem.mockResolvedValue(undefined)
  get(".read-dialog .primary").click()
  await vi.waitFor(() => expect(get(".read-player").hidden).toBe(true))
  expect(service.SpeechReadSystem).toHaveBeenCalledExactlyOnceWith("7", "ja-JP", "看文档 token=••••••")
  expect(service.SpeechVoices).not.toHaveBeenCalled()
  expect(service.SpeechSynthesize).not.toHaveBeenCalled()
})

it("only loads the DeepSeek target after choosing cloud on iOS and obtains separate consent", async () => {
  ios.mockReturnValue(true)
  get(".read-aloud").click()
  await vi.waitFor(() => expect(get(".read-dialog .primary")).not.toBeNull())
  expect(service.SpeechVoices).not.toHaveBeenCalled()
  const cloud = [...document.querySelectorAll("button")].find(b => b.textContent === "改用 DeepSeek…")!
  cloud.click()
  await vi.waitFor(() => expect(get(".read-dialog").textContent).toContain("可能产生费用"))
  expect(get(".read-dialog").textContent).toContain("Workstation")
  expect(get(".read-dialog").textContent).not.toContain("不会发送")
  expect(service.SpeechSynthesize).not.toHaveBeenCalled()
  get(".read-dialog .primary").click()
  await vi.waitFor(() => expect(service.SpeechSynthesize).toHaveBeenCalledOnce())
  expect(service.SpeechReadSystem).not.toHaveBeenCalled()
})

it.each(["stop", "host", "page", "visibility"])("cancels iOS speech on %s and drops late completions", async reason => {
  ios.mockReturnValue(true)
  history("长".repeat(920))
  const first = pending<void>()
  const second = pending<void>()
  service.SpeechReadSystem.mockReturnValueOnce(Object.assign(first.promise, { cancel: first.cancel }))
    .mockReturnValueOnce(Object.assign(second.promise, { cancel: second.cancel }))
  await confirm()
  expect(service.SpeechReadSystem).toHaveBeenCalledOnce()
  first.resolve()
  await vi.waitFor(() => expect(service.SpeechReadSystem).toHaveBeenCalledTimes(2))
  if (reason === "stop") get('.read-player [aria-label="停止朗读"]').click()
  if (reason === "host") chat.reset()
  if (reason === "page") window.dispatchEvent(new Event("pagehide"))
  if (reason === "visibility") {
    const hidden = vi.spyOn(document, "hidden", "get").mockReturnValue(true)
    document.dispatchEvent(new Event("visibilitychange"))
    hidden.mockRestore()
  }
  expect(first.cancel).not.toHaveBeenCalled()
  expect(second.cancel).toHaveBeenCalledOnce()
  second.resolve()
  await second.promise
  expect(get(".read-player").hidden).toBe(true)
  expect(service.SpeechReadSystem).toHaveBeenCalledTimes(2)
  expect(service.SpeechVoices).not.toHaveBeenCalled()
})

it("does not start after cancel or switch to a host when the selected system voice is unavailable", async () => {
  ios.mockReturnValue(true)
  get(".read-aloud").click()
  get(".read-dialog header button").click()
  await Promise.resolve()
  expect(service.SpeechReadSystem).not.toHaveBeenCalled()
  expect(get(".read-dialog")).toBeNull()
  service.SpeechReadSystem.mockRejectedValue(new Error("speech/system-unavailable"))
  await confirm()
  await vi.waitFor(() => expect(get("#notice").textContent).toContain("iOS 语音设置"))
  expect(get(".read-player").hidden).toBe(true)
  expect(service.SpeechVoices).not.toHaveBeenCalled()
  expect(service.SpeechSynthesize).not.toHaveBeenCalled()
})
