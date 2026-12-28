// @vitest-environment jsdom
import { afterEach, beforeAll, beforeEach, expect, it, vi } from "vitest"
import type { ToolContext } from "../shell"
import { tavern } from "./tavern"

const service = vi.hoisted(() => ({
  TavernShelf: vi.fn(),
  TavernChat: vi.fn(),
  TavernPersonas: vi.fn(async () => ({ personas: [], defaultPersonaId: "" })),
  TavernSend: vi.fn(),
  TavernState: vi.fn(),
  TavernSetStateValue: vi.fn(),
  TavernSetStateEnabled: vi.fn(),
}))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("../api", () => ({ api: {} }))
vi.mock("./live2d", () => ({ live2d: () => undefined }))
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => vi.fn() } }))

const room = { id: "room", user: "A", messages: [], updatedAt: 1 }
const current = {
  nodeId: 1,
  revision: "original",
  writable: true,
  canAutomate: true,
  automaticEnabled: false,
  initialized: true,
  legacy: false,
  valueExists: true,
  values: { bond: 3 },
}
const q = <T extends HTMLElement = HTMLButtonElement>(selector: string) => document.querySelector<T>(selector)!
const dialog = () => q<HTMLDialogElement>("dialog")
const draft = () => q<HTMLTextAreaElement>("[aria-label=酒馆消息]")
const tick = () => vi.advanceTimersByTimeAsync(0)
const input = () => q<HTMLTextAreaElement>(".tavern-state-input")
async function click(selector: string) {
  q(selector).click()
  await tick()
}
async function open(overrides = {}) {
  service.TavernState.mockResolvedValue({ ...current, ...overrides })
  await click(".tavern-state-open")
}
function search(query: string) {
  const box = q<HTMLInputElement>("dialog input[type=search]")
  box.value = query
  box.dispatchEvent(new Event("input"))
}
async function edit(text: string) {
  await click(".tavern-state-value")
  await click(".tavern-state-edit")
  input().value = text
  await click(".tavern-state-review")
}

let dispose: ReturnType<typeof tavern.mount>
beforeAll(() => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
})
beforeEach(async () => {
  vi.useFakeTimers()
  service.TavernShelf.mockResolvedValue([{ card: { id: "card", name: "Bird" }, chats: [room] }])
  service.TavernChat.mockResolvedValue(room)
  const root = document.createElement("section")
  document.body.replaceChildren(root)
  dispose = tavern.mount(root, {} as ToolContext)
  await tick()
  draft().value = "untouched"
})
afterEach(() => {
  dispose?.()
  document.body.replaceChildren()
  vi.useRealTimers()
  vi.resetAllMocks()
})

it("previews defaults without initializing, displays schema hints, and never evaluates imported markup", async () => {
  expect(service.TavernState).not.toHaveBeenCalled()
  const initialValues = { hp: 5, tags: ["Cold", "<img>"], bag: [{ name: "Coin", qty: 2 }], place: { where: "Inn" } }
  await open({
    valueExists: false,
    initialized: false,
    initialValuesAvailable: true,
    initialValues,
    valueJSON: JSON.stringify(initialValues),
    schema: {
      properties: {
        hp: { "x-dsh-show": "bar", minimum: -10, maximum: 10 },
        tags: { "x-dsh-show": "tags" },
        bag: { "x-dsh-show": "inventory" },
        place: { "x-dsh-show": "line" },
      },
    },
    pinPaths: ["/hp"],
    effects: [
      { type: "notice", text: "<a>note</a>" },
      { type: "run", text: "unknown" },
    ],
  })
  expect(service.TavernState).toHaveBeenCalledExactlyOnceWith("card", "room")
  expect(dialog().textContent).toContain("初始值预览")
  expect(q<HTMLProgressElement>("dialog progress").value).toBe(0.75)
  expect(dialog().textContent).toContain("已置顶")
  expect(q(".tavern-state-tags").textContent).toContain("<img>")
  expect(q(".tavern-state-list").textContent).toContain("Coin ×2")
  expect(dialog().textContent).toContain("<a>note</a>")
  expect(dialog().textContent).not.toContain("unknown")
  expect(dialog().querySelector("img,a")).toBeNull()
  search("Inn")
  expect(q(".tavern-state-value strong").textContent).toBe("place")
  expect(service.TavernSetStateValue).not.toHaveBeenCalled()
  expect(service.TavernSetStateEnabled).not.toHaveBeenCalled()
})

it("keeps hidden descendants out of search, changes and diagnostics until explicitly revealed", async () => {
  const privateValue = "unseen"
  const hidden = "/room~1key/note"
  await open({
    values: { "room/key": { note: privateValue }, other: 8 },
    hiddenPaths: [hidden],
    changes: [
      { path: hidden, oldExists: true, newExists: true, old: 1, new: 98 },
      { path: "/other", oldExists: true, newExists: true, old: 5, new: 8 },
    ],
    issues: [{ code: "permission", message: privateValue, path: hidden }],
    effects: [{ type: "notice", text: privateValue }],
  })
  expect(dialog().textContent).not.toContain(privateValue)
  expect(dialog().textContent).not.toContain("+97")
  expect(q(".tavern-state-mark").textContent).toBe("+3")
  search(privateValue)
  expect(q(".tavern-state-value")).toBeNull()
  search("")
  await click(".tavern-state-value")
  expect(q(".tavern-state-current").textContent).toContain(privateValue)
})

it.each(["line", "list", "inventory"])("keeps sensitive children out of %s previews and search", async hint => {
  const marker = "private-marker"
  const item = { place: "Inn", password: marker, token: { note: marker } }
  const values = { room: hint === "line" ? item : [item] }
  await open({
    values,
    valueJSON: JSON.stringify(values),
    schema: { properties: { room: { "x-dsh-show": hint } } },
  })
  expect(q(".tavern-state-value").textContent).toContain("Inn")
  expect(dialog().textContent).not.toContain(marker)
  search(marker)
  expect(q(".tavern-state-value")).toBeNull()
  search("Inn")
  await click(".tavern-state-value")
  expect(q(".tavern-state-current").textContent).not.toContain(marker)
  await click(".tavern-state-edit")
  expect(input().value).toBe("")
  input().value = JSON.stringify({ token: { note: marker } })
  input().dispatchEvent(new Event("input"))
  await click(".tavern-state-review")
  expect(q(".tavern-state-confirm")).not.toBeNull()
  expect(dialog().textContent).not.toContain(marker)
})

it("requires a replacement before confirming a masked string", async () => {
  await open({ values: { password: "old-marker" } })
  await click(".tavern-state-value")
  await click(".tavern-state-edit")
  expect(input().value).toBe("")
  await click(".tavern-state-review")
  expect(q(".tavern-state-confirm")).toBeNull()
  expect(service.TavernSetStateValue).not.toHaveBeenCalled()
  for (const value of ["changed", "", "new-marker"]) {
    input().value = value
    input().dispatchEvent(new Event("input"))
    expect(q(".tavern-state-review").disabled).toBe(!value)
  }
  await click(".tavern-state-review")
  expect(dialog().textContent).not.toContain("new-marker")
  service.TavernSetStateValue.mockResolvedValue({ applied: true, changed: true, snapshot: current })
  await click(".tavern-state-confirm")
  expect(service.TavernSetStateValue).toHaveBeenCalledExactlyOnceWith(
    "card",
    "room",
    "original",
    "/password",
    '"new-marker"',
  )
})

it("edits a nested legacy string by JSON Pointer with one confirmation and keeps the draft", async () => {
  const state = { ...current, legacy: true, canAutomate: false, values: { "a/~": [{ word: "old" }] } }
  await open(state)
  expect(q(".tavern-state-auto")).toBeNull()
  await click(".tavern-state-toggle")
  search("old")
  expect(q(".tavern-state-value").textContent).toContain("a/~ › [0] › word")
  await edit(" false\n")
  expect(service.TavernSetStateValue).not.toHaveBeenCalled()
  const snapshot = { ...state, revision: "new", values: { "a/~": [{ word: " false\n" }] } }
  service.TavernSetStateValue.mockResolvedValue({ applied: true, changed: true, snapshot })
  const confirm = q(".tavern-state-confirm")
  confirm.click()
  confirm.click()
  await tick()
  expect(service.TavernSetStateValue).toHaveBeenCalledExactlyOnceWith(
    "card",
    "room",
    "original",
    "/a~1~0/0/word",
    JSON.stringify(" false\n"),
  )
  expect(service.TavernChat).toHaveBeenCalledTimes(2)
  search("false")
  expect(q(".tavern-state-value").textContent).toContain("false")
  expect(draft().value).toBe("untouched")
  expect(service.TavernSend).not.toHaveBeenCalled()
})

it("validates JSON, sends original tokens and shows the actual value after rules clamp a request", async () => {
  await open()
  await edit("invalid")
  expect(q(".tavern-state-confirm")).toBeNull()
  expect(service.TavernSetStateValue).not.toHaveBeenCalled()
  input().value = "9007199254740993"
  await click(".tavern-state-review")
  expect(dialog().textContent).toContain("可能同时改变其他状态")
  service.TavernSetStateValue.mockResolvedValue({
    applied: true,
    changed: true,
    snapshot: { ...current, values: { bond: 10 }, revision: "new" },
    receipts: [{ clamps: [{ requested: "private", actual: 10 }] }],
  })
  await click(".tavern-state-confirm")
  expect(service.TavernSetStateValue).toHaveBeenCalledExactlyOnceWith(
    "card",
    "room",
    "original",
    "/bond",
    "9007199254740993",
  )
  expect(dialog().textContent).toContain("按角色卡限制调整")
  expect(dialog().textContent).not.toContain("private")
  expect(q(".tavern-state-value").textContent).toContain("10")
  await edit("null")
  service.TavernSetStateValue.mockResolvedValue({
    applied: false,
    changed: false,
    snapshot: current,
    issues: [{ code: "derived", message: "private" }],
  })
  await click(".tavern-state-confirm")
  expect(service.TavernSetStateValue).toHaveBeenLastCalledWith("card", "room", "new", "/bond", "null")
  expect(dialog().textContent).toContain("不允许手动修改")
  expect(dialog().textContent).not.toContain("private")
  expect(service.TavernChat).toHaveBeenCalledTimes(2)
})

it("preserves numeric tokens when editing a sibling in the parent object and reading back the result", async () => {
  const valueJSON = String.raw`{"bag":{"2":9007199254740993,"1":[-9223372036854775808,1.0,1e-4,-0],"note":"A","quoted":"\"3\" 9007199254740993"}}`
  const values = JSON.parse(valueJSON)
  await open({
    values,
    valueJSON,
    changes: [{ path: "/bag/2", oldExists: true, newExists: true, old: 1, new: values.bag[2] }],
  })
  await click(".tavern-state-toggle")
  expect(dialog().textContent).not.toContain("+9007199254740991")
  await click(".tavern-state-value")
  expect(q(".tavern-state-current").textContent).toContain('"2": 9007199254740993')
  await click(".tavern-state-edit")
  const original = input().value
  expect(original).toContain("-9223372036854775808,")
  expect(original).toMatch(/1\.0,\s+1e-4,\s+-0/)
  expect(original).toContain(String.raw`"quoted": "\"3\" 9007199254740993"`)
  input().value = original.replace('"A"', '"B"')
  await click(".tavern-state-review")
  const savedJSON = valueJSON.replace('"A"', '"B"')
  service.TavernSetStateValue.mockResolvedValue({
    applied: true,
    changed: true,
    snapshot: { ...current, revision: "next", values: JSON.parse(savedJSON), valueJSON: savedJSON },
  })
  await click(".tavern-state-confirm")
  expect(service.TavernSetStateValue).toHaveBeenCalledExactlyOnceWith(
    "card",
    "room",
    "original",
    "/bag",
    original.replace('"A"', '"B"'),
  )
  search("-9223372036854775808")
  expect(q(".tavern-state-value").textContent).toContain("bag › 1 › [0]")
  await click(".tavern-state-value")
  await click(".tavern-state-edit")
  expect(input().value).toBe("-9223372036854775808")
})

it("shows exact preview numbers in inventory and keeps numeric-looking strings as text", async () => {
  const valueJSON = '{"bag":[{"name":"Coin","qty":9007199254740993}],"text":"9007199254740993"}'
  await open({
    valueExists: false,
    initialValuesAvailable: true,
    initialValues: JSON.parse(valueJSON),
    valueJSON,
    schema: { properties: { bag: { "x-dsh-show": "inventory" } } },
  })
  expect(q(".tavern-state-list").textContent).toBe("Coin ×9007199254740993")
  search("text")
  await click(".tavern-state-value")
  await click(".tavern-state-edit")
  expect(input().value).toBe("9007199254740993")
  expect(dialog().textContent).toContain("按原文保存")
})

it("uses fresh revisions to toggle automatic rules and never writes stale edits twice", async () => {
  await open()
  expect(dialog().textContent).toContain("公开状态摘要")
  expect(dialog().textContent).toContain("规则提示")
  expect(dialog().textContent).toContain("允许模型写入的字段")
  expect(dialog().textContent).toContain("update_state")
  expect(dialog().textContent).toContain("不额外调用模型")
  expect(dialog().textContent).toContain("不运行脚本")
  service.TavernSetStateEnabled.mockResolvedValueOnce({
    ...current,
    revision: "on",
    automaticEnabled: true,
  }).mockResolvedValueOnce({ ...current, revision: "off", automaticEnabled: false })
  await click(".tavern-state-auto")
  expect(service.TavernSetStateEnabled).toHaveBeenCalledExactlyOnceWith("card", "room", "original", true)
  expect(q(".tavern-state-auto").textContent).toBe("关闭自动更新")
  await click(".tavern-state-auto")
  expect(service.TavernSetStateEnabled).toHaveBeenLastCalledWith("card", "room", "on", false)
  expect(service.TavernChat).toHaveBeenCalledTimes(3)
  await edit("5")
  service.TavernSetStateValue.mockRejectedValueOnce(new Error("tavern/state-stale"))
  await click(".tavern-state-confirm")
  expect(service.TavernSetStateValue).toHaveBeenCalledExactlyOnceWith("card", "room", "off", "/bond", "5")
  expect(dialog().textContent).toContain("状态已变更")
  expect(q(".tavern-state-confirm")).toBeNull()
  await click(".tavern-state-body button")
  expect(service.TavernState).toHaveBeenCalledTimes(2)
  expect(service.TavernSetStateValue).toHaveBeenCalledOnce()
})

it("shows a protected state as unavailable and treats saved null separately from an absent value", async () => {
  await open({
    writable: false,
    canAutomate: false,
    initialized: false,
    valueExists: false,
    values: null,
    issues: [{ code: "state-protected", message: "private" }],
  })
  expect(dialog().textContent).toContain("受保护")
  expect(dialog().textContent).not.toContain("private")
  expect(q(".tavern-state-value")).toBeNull()
  expect(q(".tavern-state-auto")).toBeNull()
  dialog().close()
  await open({ values: null, writable: false, canAutomate: false, initialValuesAvailable: true, initialValues: 5 })
  expect(q(".tavern-state-value").textContent).toContain("null")
  await click(".tavern-state-value")
  expect(q(".tavern-state-edit")).toBeNull()
})
