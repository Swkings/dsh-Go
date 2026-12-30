// @vitest-environment jsdom
import { afterEach, beforeAll, beforeEach, expect, it, vi } from "vitest"
import type { ToolContext } from "../shell"
import { companion } from "./companion"
import { live2d } from "./live2d"
import { stageLine } from "./live2dStage"

const calls = vi.hoisted(() => ({ Live2D: vi.fn(), Companion: vi.fn() }))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => calls)
vi.mock("../api", () => ({ api: {} }))
vi.mock("@wailsio/runtime", () => ({ Events: { On: vi.fn() } }))

const pack = { installed: true, revision: "r1", name: "Test", author: "A", license: "B", source: "<a>local</a>" }
const stage = { url: "http://127.0.0.1:34843/fixture/app/index.html", ticket: "first" }
const { Live2D, Companion } = calls
const control = (label: string) => [...document.querySelectorAll("button")].find(b => b.textContent === label)!
const frame = () => document.querySelector<HTMLIFrameElement>(".live2d iframe")!
const settle = () => vi.advanceTimersByTimeAsync(0)
const click = async (label: string) => {
  control(label).click()
  await settle()
}

let dispose: (() => void) | undefined
function mount(card = "", interact?: (type: string) => Promise<void>) {
  const component = live2d(card, interact)
  document.body.append(component.element)
  dispose = component.dispose
  return component
}

class Channel {
  port1 = { postMessage: vi.fn(), close: vi.fn(), onmessage: (_: { data: unknown }) => {} }
  port2 = { close: vi.fn() }
  constructor() {
    channel = this
  }
  deliver(data: unknown) {
    this.port1.onmessage({ data })
  }
}
let channel: Channel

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
  vi.useFakeTimers()
  vi.stubGlobal("MessageChannel", Channel)
  Live2D.mockImplementation(async (op, card) => {
    if (op === "info") return pack
    if (op === "open") return { ...stage, url: stage.url + (card ? "?bare=1" : "") }
    return null
  })
})
afterEach(() => {
  dispose?.()
  document.body.replaceChildren()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
  vi.useRealTimers()
})

it("waits for explicit actions, rereads installation, and treats credits as text", async () => {
  Live2D.mockResolvedValueOnce({ installed: false }).mockResolvedValueOnce({ cancelled: true })
  mount("character")
  expect(Live2D).not.toHaveBeenCalled()
  await click("Live2D 舞台")
  await click("导入素材包")
  expect(control("打开舞台")).toBeUndefined()
  expect(document.querySelector(".live2d [role=alert]")?.textContent).toBe("")
  await click("导入素材包")
  expect(Live2D.mock.calls).toEqual([
    ["info", "character", ""],
    ["import", "character", ""],
    ["import", "character", ""],
    ["info", "character", ""],
  ])
  expect(document.body.textContent).toContain("<a>local</a>")
  expect(document.querySelector("iframe,a")).toBeNull()
})

it("checks the reviewed revision, retires stale actions and never retries a write", async () => {
  mount()
  await click("Live2D 舞台")
  await click("替换素材包")
  await click("取消")
  expect(Live2D).toHaveBeenCalledOnce()
  await click("替换素材包")
  Live2D.mockRejectedValueOnce(new Error("live2d/stale"))
  await click("确定")
  expect(document.body.textContent).toContain("本机素材已更改")
  expect(control("打开舞台")).toBeUndefined()
  Live2D.mockResolvedValueOnce({ ...pack, revision: "r2", problem: "live2d/noRuntime" })
  await click("重试")
  expect(document.body.textContent).toContain("没有 Live2D 运行库")
  expect(control("打开舞台")).toBeUndefined()
  await click("移除素材")
  Live2D.mockResolvedValueOnce({ installed: false }).mockResolvedValueOnce({ installed: false })
  await click("确定")
  expect(Live2D.mock.calls).toEqual([
    ["info", "", ""],
    ["import", "", "r1"],
    ["info", "", ""],
    ["remove", "", "r2"],
    ["info", "", ""],
  ])
  expect(control("导入素材包")).toBeDefined()
})

it("leaves no destructive dialog or pending file picker after leaving", async () => {
  mount()
  await click("Live2D 舞台")
  await click("移除素材")
  const old = control("确定")
  dispose?.()
  old.click()
  expect(document.querySelector("dialog")).toBeNull()
  expect(Live2D).toHaveBeenCalledOnce()
  document.body.replaceChildren()
  mount()
  await click("Live2D 舞台")
  await click("替换素材包")
  const request = Object.assign(new Promise(() => {}), { cancel: vi.fn() })
  Live2D.mockReturnValueOnce(request)
  await click("确定")
  dispose?.()
  expect(request.cancel).toHaveBeenCalledOnce()
})

it("transfers one private port, applies only authorized companion events, and preserves the frame across refresh", async () => {
  const snapshot = {
    connection: "generation",
    storeId: "book",
    revision: 8,
    asOf: 100,
    state: {
      valence: 0.6,
      energy: 0.3,
      closeness: 0.8,
      activity: "play",
      activityUntil: 5100,
      private: "not-for-stage",
    },
    capabilities: {},
  }
  Companion.mockImplementation(async op => (op === "state" ? snapshot : { eventApplied: true }))
  dispose = companion.mount(document.body, { connected: true } as ToolContext) ?? undefined
  await settle()
  await click("Live2D 舞台")
  await click("打开舞台")
  const owner = frame()
  expect(owner.getAttribute("sandbox")).toBe("allow-scripts")
  expect(owner.referrerPolicy).toBe("no-referrer")
  const send = vi.spyOn(owner.contentWindow!, "postMessage").mockImplementation(() => {})
  owner.dispatchEvent(new Event("load"))
  expect(send).toHaveBeenCalledWith("dsh:live2d", "*", [channel.port2])
  const pat = { type: "touch", kind: "pat", zone: "head" }
  channel.deliver(pat)
  window.dispatchEvent(new MessageEvent("message", { data: { type: "ready" } }))
  expect(owner.classList.contains("ready")).toBe(false)
  await vi.advanceTimersByTimeAsync(2000)
  channel.deliver({ type: "ready" })
  expect(channel.port1.postMessage.mock.calls).toEqual([
    [{ type: "vitals", valence: 0.6, energy: 0.3, closeness: 0.8 }],
    [{ type: "activity", name: "play", remainingMs: 3000 }],
  ])
  channel.deliver({ type: "object", id: "clear" })
  channel.deliver({ type: "touch", kind: "tap", zone: "face" })
  expect(document.body.textContent).toContain("别戳脸啦")
  expect(Companion.mock.calls.filter(([op]) => op === "interact")).toHaveLength(0)
  for (const event of [pat, { ...pat, kind: "hug" }, { type: "object", id: "snack" }]) {
    channel.deliver(event)
    await settle()
    expect(frame()).toBe(owner)
  }
  expect(Companion.mock.calls.filter(([op]) => op === "interact")).toEqual(
    ["pet", "pet", "snack"].map(type => [
      "interact",
      { connection: "generation", storeId: "book", expectedRevision: 8, type },
    ]),
  )
  dispose?.()
  channel.deliver(pat)
  expect(Companion.mock.calls.filter(([op]) => op === "interact")).toHaveLength(3)
  expect(channel.port1.close).toHaveBeenCalledOnce()
  expect(frame()).toBeNull()
  expect(Live2D).toHaveBeenLastCalledWith("close", "", "first")
})

it("sends tavern cues without text, honors markers and uses the first expression", async () => {
  const { cue } = mount("card")
  cue("assistant", "【表情：难过】\n她笑了。🌊 [expression:happy]")
  expect(stageLine("We met.\n\n【情绪： 难过 】\n\n [Expression:joy]There.")).toEqual({
    text: "We met.\n\nThere.",
    marker: "难过",
  })
  await click("Live2D 舞台")
  await click("打开舞台")
  expect(frame().src).toBe(stage.url + "?bare=1")
  channel.deliver({ type: "ready" })
  const post = channel.port1.postMessage
  expect(post.mock.calls).toEqual([
    [{ type: "quiet" }],
    [{ type: "mood", mood: "idle" }],
    [{ type: "say", chars: 5 }],
    [{ type: "emotion", name: "sad" }],
  ])
  cue("assistant", "她脸红了，又忍不住笑出声。")
  expect(post).toHaveBeenLastCalledWith({ type: "emotion", name: "shy" })
  cue("assistant", "她冷笑一声。")
  expect(post).toHaveBeenLastCalledWith({ type: "say", chars: 6 })
  cue("user", "private message")
  expect(post).toHaveBeenLastCalledWith({ type: "mood", mood: "listening" })
  cue("thinking")
  expect(post).toHaveBeenLastCalledWith({ type: "mood", mood: "thinking" })
  channel.deliver({ type: "object", id: "play" })
  expect(Companion).not.toHaveBeenCalled()
  const hidden = vi.spyOn(document, "hidden", "get").mockReturnValue(true)
  document.dispatchEvent(new Event("visibilitychange"))
  expect(post).toHaveBeenLastCalledWith({ type: "pause" })
  hidden.mockReturnValue(false)
  document.dispatchEvent(new Event("visibilitychange"))
  expect(post).toHaveBeenLastCalledWith({ type: "resume" })
  await click("关闭舞台")
  expect(frame()).toBeNull()
  expect(Live2D.mock.calls).toEqual([
    ["info", "card", ""],
    ["open", "card", "r1"],
    ["close", "card", "first"],
  ])
})

it("closes a late native open by its own ticket after the panel has been disposed", async () => {
  mount("old")
  await click("Live2D 舞台")
  let resolve!: (v: unknown) => void
  const request = Object.assign(new Promise(done => (resolve = done)), { cancel: vi.fn() })
  Live2D.mockReturnValueOnce(request)
  await click("打开舞台")
  dispose?.()
  resolve(stage)
  await settle()
  expect(request.cancel).not.toHaveBeenCalled()
  expect(Live2D).toHaveBeenLastCalledWith("close", "old", "first")
  expect(frame()).toBeNull()
})

it("rejects foreign stage addresses and reports runtime failures without leaking URLs or ticket details", async () => {
  mount()
  await click("Live2D 舞台")
  Live2D.mockResolvedValueOnce({ ...stage, url: "https://invalid.invalid/fixture/app/index.html" })
  await click("打开舞台")
  expect(frame()).toBeNull()
  expect(Live2D).toHaveBeenLastCalledWith("close", "", "first")
  Live2D.mockRejectedValueOnce(new Error("live2d/noRuntime (private-path)"))
  await click("打开舞台")
  expect(document.body.textContent).toContain("没有 Live2D 运行库")
  expect(document.body.textContent).not.toMatch(/invalid|private-path|first/)
})

it("releases failed and timed-out frames and ignores a stale channel", async () => {
  mount()
  await click("Live2D 舞台")
  await click("打开舞台")
  const first = channel
  await vi.advanceTimersByTimeAsync(40000)
  expect(frame()).toBeNull()
  expect(document.body.textContent).toContain("模型加载失败")
  await click("打开舞台")
  first.deliver({ type: "ready" })
  expect(frame().classList.contains("ready")).toBe(false)
  channel.deliver({ type: "error", message: "private" })
  await settle()
  expect(frame()).toBeNull()
  expect(document.body.textContent).not.toContain("private")
  expect(Live2D.mock.calls.filter(([op]) => op === "close")).toHaveLength(2)
})

const stored = { name: "<b>A</b>", author: "Maker", key: "abcdef01234567", ticket: "selected" }

it("keeps the current character on add, then switches with the reviewed ticket and rereads", async () => {
  mount()
  await click("Live2D 舞台")
  Live2D.mockResolvedValueOnce({}).mockResolvedValueOnce({ ...pack, revision: "r2", name: "B", shelf: [stored] })
  await click("添加角色")
  expect(document.querySelector(".live2d-info")?.textContent).toContain("<b>A</b> · Maker · abcdef")
  expect(document.querySelector(".live2d-info b")).toBeNull()
  await click("切换角色")
  expect(Live2D.mock.calls).toEqual([
    ["info", "", ""],
    ["add", "", "r1"],
    ["info", "", ""],
    ["activate", "", "selected"],
    ["info", "", ""],
  ])
  expect(document.body.textContent).not.toContain("其他角色")
  expect(document.querySelector(".live2d-info")?.textContent).not.toContain("<b>A</b>")
})

it("permits bringing a character back with no active model and rejects stale choices", async () => {
  Live2D.mockResolvedValueOnce({ installed: false, shelf: [stored] })
  mount()
  await click("Live2D 舞台")
  expect(control("打开舞台")).toBeUndefined()
  Live2D.mockRejectedValueOnce(new Error("live2d/stale"))
  await click("切换角色")
  expect(Live2D).toHaveBeenLastCalledWith("activate", "", "selected")
  expect(control("切换角色")).toBeUndefined()
  expect(document.body.textContent).toContain("本机素材已更改")
})

it("confirms deletion of the named inactive character independently of the active stage", async () => {
  Live2D.mockResolvedValueOnce({ ...pack, shelf: [stored] })
  mount()
  await click("Live2D 舞台")
  const remove = [...document.querySelectorAll<HTMLButtonElement>(".live2d-info button")].find(
    b => b.textContent === "移除素材",
  )!
  remove.click()
  expect(document.querySelector("dialog")?.textContent).toContain("<b>A</b>")
  await click("取消")
  expect(Live2D).toHaveBeenCalledOnce()
  remove.click()
  await click("确定")
  expect(Live2D.mock.calls).toEqual([
    ["info", "", ""],
    ["removeShelved", "", "selected"],
    ["info", "", ""],
  ])
  expect(control("打开舞台")).toBeDefined()
  expect(document.body.textContent).not.toContain("<b>A</b>")
})

it("never shows companion shelf controls for a tavern character", async () => {
  Live2D.mockResolvedValueOnce({ ...pack, shelf: [stored] })
  mount("card")
  await click("Live2D 舞台")
  expect(control("添加角色")).toBeUndefined()
  expect(control("切换角色")).toBeUndefined()
  expect(document.body.textContent).not.toContain("<b>A</b>")
  expect(control("替换素材包")).toBeDefined()
})
