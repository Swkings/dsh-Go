// @vitest-environment jsdom
import { afterEach, beforeAll, beforeEach, expect, it, vi } from "vitest"
import { companionLight } from "./companionLight"

const mocks = vi.hoisted(() => ({ Companion: vi.fn(), On: vi.fn(), off: vi.fn() }))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => mocks)
vi.mock("@wailsio/runtime", () => ({ Events: { On: mocks.On } }))
vi.mock("../api", () => ({ api: {} }))
vi.mock("../requestID", () => ({ requestID: () => "turn" }))

const { Companion, On, off } = mocks
const initial = {
  revision: "r1",
  api: "anthropic-messages",
  baseURL: "https://api.deepseek.com/anthropic",
  model: "deepseek-flash",
  hasKey: true,
  lines: [
    { role: "user", text: "Yesterday" },
    { role: "assistant", text: "Hello" },
  ],
  draft: "Today",
}
const ask = ["lightSend", { revision: "r1", draft: "Today", id: "turn" }]
const settle = () => vi.advanceTimersByTimeAsync(0)
const find = (text: string) => [...document.querySelectorAll("button")].find(b => b.textContent === text)!
async function click(text: string) {
  find(text).click()
  await settle()
}
const draft = () => document.querySelector("textarea")!
const password = () => document.querySelector<HTMLInputElement>("input[type=password]")!
function edit(element: HTMLInputElement | HTMLTextAreaElement, value: string) {
  element.value = value
  element.dispatchEvent(new Event("input"))
}
function deferred() {
  let resolve!: (next: typeof initial) => void
  let reject!: (reason: Error) => void
  const call = new Promise<typeof initial>((ok, no) => {
    resolve = ok
    reject = no
  })
  const cancel = vi.fn(() => reject(new Error("cancelled")))
  Companion.mockReturnValueOnce(Object.assign(call, { cancel }))
  return { resolve, reject, cancel }
}

let dispose: () => void
async function mount(state = initial, owner: HTMLElement = document.body) {
  const root = document.createElement("div")
  owner.append(root)
  Companion.mockResolvedValueOnce(state)
  dispose = companionLight(root)
  await settle()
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
  vi.useFakeTimers()
  vi.resetAllMocks()
  On.mockReturnValue(off)
})
afterEach(async () => {
  dispose()
  await settle()
  vi.useRealTimers()
  document.body.replaceChildren()
})

it("loads locally, reviews exactly the transmitted window and renders only this stream as text", async () => {
  const lines = Array.from({ length: 30 }, (_, i) => ({
    role: i % 2 ? "assistant" : "user",
    text: "item-" + i + ".",
  }))
  await mount({ ...initial, lines })
  expect(document.querySelector(".companion-light")).not.toBeNull()
  expect(draft().value).toBe("Today")
  expect(document.body.textContent).toContain("item-0.")
  await click("发送")
  const preview = document.querySelector("dialog")!
  expect(preview.textContent).toContain(initial.baseURL)
  expect(preview.textContent).toContain(initial.model)
  expect(preview.textContent).toContain("最近 22 条历史消息")
  expect(preview.textContent).not.toContain("item-7.")
  expect(preview.textContent).toContain("item-8.")
  expect(preview.textContent).toContain("Today")
  await click("取消")
  expect(Companion.mock.calls).toEqual([["lightLoad", null]])
  expect(On).not.toHaveBeenCalled()
  const request = deferred()
  await click("发送")
  await click("确认发送")
  expect(Companion.mock.calls[1]).toEqual(ask)
  expect(find("发送").disabled).toBe(true)
  expect(On).toHaveBeenCalledWith("companion:light", expect.any(Function))
  const stream = On.mock.calls[0][1]
  stream({ data: { id: "other", delta: "another session" } })
  stream({ data: { id: "turn", delta: "first" } })
  stream({ data: { id: "turn", delta: "<img>second" } })
  expect(document.body.textContent).not.toContain("another session")
  expect(document.body.textContent).toContain("first<img>second")
  expect(document.querySelector("img")).toBeNull()
  request.resolve({
    ...initial,
    revision: "r2",
    lines: [...lines, { role: "user", text: "Today" }, { role: "assistant", text: "final" }],
    draft: "",
  })
  await settle()
  expect(draft().value).toBe("")
  expect(document.body.textContent).toContain("final")
  expect(document.body.textContent).not.toContain("first")
  expect(off).toHaveBeenCalledOnce()
})

it("waits for the latest durable draft before sending, even with an earlier edit still in flight", async () => {
  await mount()
  const older = deferred()
  edit(draft(), "older")
  await vi.advanceTimersByTimeAsync(400)
  expect(Companion.mock.calls[1]).toEqual(["lightDraft", { revision: "r1", draft: "older" }])
  const latest = deferred()
  const sending = deferred()
  edit(draft(), "latest")
  await click("发送")
  await click("确认发送")
  expect(Companion).toHaveBeenCalledTimes(2)
  older.resolve({ ...initial, revision: "r2", draft: "older" })
  await settle()
  expect(draft().value).toBe("latest")
  expect(Companion.mock.calls[2]).toEqual(["lightDraft", { revision: "r2", draft: "latest" }])
  expect(Companion).toHaveBeenCalledTimes(3)
  latest.resolve({ ...initial, revision: "r3", draft: "latest" })
  await settle()
  expect(Companion.mock.calls[3]).toEqual(["lightSend", { revision: "r3", draft: "latest", id: "turn" }])
  sending.reject(new Error("companion-light/bad-key secret detail"))
  await settle()
  expect(document.body.textContent).toContain("模型服务拒绝了密钥")
  expect(document.body.textContent).not.toContain("secret detail")
  expect(draft().value).toBe("latest")
  await vi.advanceTimersByTimeAsync(1000)
  expect(Companion).toHaveBeenCalledTimes(4)
})

it("blocks stale consent and does not send after a failed draft write or reload without approval", async () => {
  await mount()
  await click("发送")
  edit(draft(), "different")
  await click("确认发送")
  expect(Companion).toHaveBeenCalledOnce()
  Companion.mockRejectedValueOnce(new Error("companion-light/changed private content"))
  await click("发送")
  await click("确认发送")
  expect(Companion).toHaveBeenCalledTimes(2)
  expect(Companion.mock.calls[1][0]).toBe("lightDraft")
  expect(On).not.toHaveBeenCalled()
  expect(document.body.textContent).not.toContain("private content")
  expect(document.body.textContent).toContain("本机伙伴记录已更改")
  await click("重新读取")
  await click("取消")
  expect(draft().value).toBe("different")
  Companion.mockResolvedValueOnce({ ...initial, draft: "stored" })
  await click("重新读取")
  await click("确定")
  expect(Companion.mock.calls[2]).toEqual(["lightLoad", null])
  expect(draft().value).toBe("stored")
})

it("separates saving credentials from sending and forgets unsaved input across API and address changes", async () => {
  await mount({ ...initial, hasKey: false })
  await click("发送")
  expect(document.body.textContent).toContain("请先在模型设置中保存 API 密钥")
  expect(document.querySelector("dialog")).toBeNull()
  const key = password()
  edit(key, "fixture")
  await click("发送")
  expect(document.body.textContent).toContain("请先保存修改后的模型设置")
  expect(Companion).toHaveBeenCalledOnce()
  Companion.mockResolvedValueOnce({ ...initial, revision: "r2" })
  await click("保存设置")
  const { api, baseURL, model } = initial
  expect(Companion.mock.calls[1]).toEqual([
    "lightConfigure",
    { revision: "r1", api, baseURL, model, apiKey: "fixture" },
  ])
  expect(key.value).toBe("")
  expect(document.body.textContent).not.toContain("fixture")
  edit(document.querySelector<HTMLInputElement>("input[type=text]")!, "local-model")
  Companion.mockResolvedValueOnce({ ...initial, model: "local-model", revision: "r3" })
  await click("保存设置")
  expect(Companion.mock.calls[2][1]).toEqual({ revision: "r2", api, baseURL, model: "local-model", apiKey: "" })
  edit(key, "do-not-reuse")
  const select = document.querySelector("select")!
  select.value = "openai-completions"
  select.dispatchEvent(new Event("change"))
  expect(key.value).toBe("")
  edit(key, "changed-again")
  const address = "http://127.0.0.1:8080/v1"
  edit(document.querySelector<HTMLInputElement>("input[type=url]")!, address)
  expect(key.value).toBe("")
  const local = { api: select.value, baseURL: address, model: "local-model" }
  Companion.mockResolvedValueOnce({ ...initial, ...local, revision: "r4", hasKey: false })
  await click("保存设置")
  expect(Companion.mock.calls[3]).toEqual(["lightConfigure", { revision: "r3", ...local, apiKey: "" }])
  await click("发送")
  expect(document.querySelector("dialog")?.textContent).toContain(address)
  Companion.mockRejectedValueOnce(new Error("undisclosed provider data"))
  await click("确认发送")
  expect(Companion.mock.calls[4]).toEqual(["lightSend", { revision: "r4", draft: "Today", id: "turn" }])
  expect(document.body.textContent).not.toContain("undisclosed provider data")
  expect(document.body.textContent).toContain("伙伴操作失败")
})

it("keeps clear and forget independent and requires explicit confirmation", async () => {
  await mount()
  await click("清空聊天记录")
  expect(document.querySelector("dialog")?.textContent).toContain("角色素材和密钥会保留")
  await click("取消")
  await click("忘记密钥")
  await click("取消")
  expect(Companion).toHaveBeenCalledOnce()
  Companion.mockResolvedValueOnce({ ...initial, revision: "r2", hasKey: false })
  await click("忘记密钥")
  await click("确定")
  expect(Companion.mock.calls[1]).toEqual(["lightForget", { revision: "r1" }])
  expect(document.body.textContent).toContain("Yesterday")
  expect(draft().value).toBe("Today")
  expect(find("忘记密钥").hidden).toBe(true)
  Companion.mockResolvedValueOnce({ ...initial, revision: "r3", hasKey: false, lines: [], draft: "" })
  await click("清空聊天记录")
  await click("确定")
  expect(Companion.mock.calls[2]).toEqual(["lightClear", { revision: "r2" }])
  expect(document.body.textContent).not.toContain("Yesterday")
  expect(draft().value).toBe("")
  expect(document.body.textContent).toContain(initial.model)
})

it("stops a partial reply, preserves the draft and cancels subsequent work on owner close", async () => {
  const owner = document.createElement("dialog")
  document.body.append(owner)
  owner.showModal()
  await mount(initial, owner)
  const first = deferred()
  await click("发送")
  await click("确认发送")
  On.mock.calls[0][1]({ data: { id: "turn", delta: "partial" } })
  await click("停止生成")
  expect(first.cancel).toHaveBeenCalledOnce()
  expect(off).toHaveBeenCalledOnce()
  expect(document.body.textContent).not.toContain("partial")
  expect(draft().value).toBe("Today")
  const again = deferred()
  await click("发送")
  await click("确认发送")
  expect(Companion.mock.calls[2]).toEqual(ask)
  owner.close()
  dispose()
  await settle()
  expect(again.cancel).toHaveBeenCalledOnce()
  expect(off).toHaveBeenCalledTimes(2)
  expect(document.querySelector(".companion-light")).toBeNull()
})

it("flushes a pending edit on navigation without dispatching an open send prompt", async () => {
  await mount()
  edit(draft(), "unfinished")
  Companion.mockResolvedValueOnce({ ...initial, draft: "unfinished", revision: "r2" })
  await click("发送")
  const stale = find("确认发送")
  window.dispatchEvent(new Event("pagehide"))
  stale.click()
  await vi.advanceTimersByTimeAsync(500)
  expect(Companion.mock.calls).toEqual([
    ["lightLoad", null],
    ["lightDraft", { revision: "r1", draft: "unfinished" }],
  ])
  expect(document.querySelector("dialog")).toBeNull()
  expect(On).not.toHaveBeenCalled()
})

it("never sends after a dialog closes during draft persistence, even before the close event", async () => {
  const owner = document.createElement("dialog")
  document.body.append(owner)
  owner.showModal()
  await mount(initial, owner)
  const saved = deferred()
  edit(draft(), "last edit")
  await click("发送")
  await click("确认发送")
  expect(Companion.mock.calls[1]).toEqual(["lightDraft", { revision: "r1", draft: "last edit" }])
  owner.open = false
  saved.resolve({ ...initial, revision: "r2", draft: "last edit" })
  await settle()
  owner.dispatchEvent(new Event("close"))
  expect(Companion).toHaveBeenCalledTimes(2)
  expect(On).not.toHaveBeenCalled()
  expect(document.querySelector(".companion-light")).toBeNull()
})
