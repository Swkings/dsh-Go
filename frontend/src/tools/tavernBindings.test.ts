// @vitest-environment jsdom
import { afterEach, beforeAll, beforeEach, expect, it, vi } from "vitest"
import type { ToolContext } from "../shell"
import { tavern } from "./tavern"
import { tavernError } from "./tavernError"

const service = vi.hoisted(() => ({
  TavernShelf: vi.fn(),
  TavernChat: vi.fn(),
  TavernPersonas: vi.fn(async () => ({ personas: [], defaultPersonaId: "" })),
  TavernPacks: vi.fn(),
  TavernBindings: vi.fn(),
  TavernPreviewBindings: vi.fn(),
  TavernSetBindings: vi.fn(),
}))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("../api", () => ({ api: {} }))
vi.mock("./live2d", () => ({ live2d: () => undefined }))
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => vi.fn() } }))

const token = { domainId: "local", revision: 2 }
const room = { id: "chat", messages: [], updatedAt: 1 }
const chatTarget = { kind: "chat", cardId: "host", chatId: "chat" }
const first = {
  name: "<i>Harbour</i>",
  externalPackId: "harbour",
  ref: { installedPackId: "local-pack", packVersion: "spring" },
  digest: "digest",
  removed: false,
  resources: null,
  availability: token,
}
const newest = { ...first, ref: { ...first.ref, packVersion: "summer" } }
const other = {
  ...first,
  name: "Forest",
  externalPackId: "forest",
  ref: { installedPackId: "another", packVersion: "1" },
}
const bound = {
  bindingId: "first",
  enabled: true,
  removed: false,
  unavailable: false,
  onceEpoch: 1,
  name: first.name,
  packRef: first.ref,
  books: 2,
  regexes: 4,
  issues: null,
}
const second = { ...bound, bindingId: "second", name: other.name, packRef: other.ref }
const deleted = { ...bound, bindingId: "deleted", removed: true, enabled: false }
const q = <T extends HTMLElement = HTMLButtonElement>(s: string) => document.querySelector<T>(s)!
const dialog = () => q<HTMLDialogElement>("dialog")
const pick = () => q<HTMLSelectElement>(".tavern-binding-version")
const tick = () => vi.advanceTimersByTimeAsync(0)
async function click(selector: string) {
  q(selector).click()
  await tick()
}
async function press(text: string) {
  const b = [...dialog().querySelectorAll("button")].find(node => node.textContent === text)
  expect(b, text).toBeDefined()
  b!.click()
  await tick()
}
function switchVersion(name: string) {
  const version = pick()
  version.value = name
  version.dispatchEvent(new Event("change"))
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
beforeEach(() => {
  vi.useFakeTimers()
  service.TavernPacks.mockResolvedValue([first, newest, other])
  service.TavernBindings.mockResolvedValue({ token, bindings: [] })
  service.TavernSetBindings.mockImplementation(async (_, __, operationId) => ({ operationId, changed: true }))
})
async function mount(chats = true) {
  const root = document.createElement("section")
  document.body.replaceChildren(root)
  service.TavernShelf.mockResolvedValue([{ card: { id: "host", name: "Pilot" }, chats: chats ? [room] : [] }])
  service.TavernChat.mockResolvedValue(room)
  dispose = tavern.mount(root, {} as ToolContext)
  await tick()
}
afterEach(() => {
  dispose?.()
  document.body.replaceChildren()
  vi.useRealTimers()
  vi.resetAllMocks()
})

it("opens character scope without a chat and guides empty libraries without offering writes", async () => {
  await mount(false)
  service.TavernBindings.mockResolvedValue({ token: { domainId: "", revision: 0 }, bindings: null })
  expect(service.TavernBindings).not.toHaveBeenCalled()
  await click(".tavern-bindings-character")
  expect(service.TavernBindings).toHaveBeenCalledExactlyOnceWith({ kind: "character", cardId: "host" })
  expect(dialog().textContent).toContain("导入可用版本")
  expect(q(".tavern-bindings-save")).toBeNull()
  expect(service.TavernPacks).not.toHaveBeenCalled()
  await click("dialog header button")
  await click(".tavern-bindings-chat")
  expect(dialog()).toBeNull()
  service.TavernPacks.mockResolvedValue(null)
  await click(".tavern-packs-open")
  await click(".tavern-bindings-global")
  expect(service.TavernBindings).toHaveBeenLastCalledWith({ kind: "global" })
  expect(dialog().querySelectorAll("fieldset")).toHaveLength(1)
  expect(q(".tavern-binding-add")).toBeNull()
  await press("返回")
  expect(q(".tavern-pack-import")).not.toBeNull()
  expect(service.TavernSetBindings).not.toHaveBeenCalled()
})

it("prefills the selected version as an unsaved global row and guards back navigation", async () => {
  await mount()
  await click(".tavern-packs-open")
  await click(".tavern-pack-entry")
  const version = q<HTMLSelectElement>(".tavern-pack-version")
  version.value = "spring"
  version.dispatchEvent(new Event("change"))
  await click(".tavern-bindings-add-global")
  expect(service.TavernBindings).toHaveBeenCalledExactlyOnceWith({ kind: "global" })
  expect(service.TavernPacks).toHaveBeenLastCalledWith(false)
  expect(pick().value).toBe("spring")
  expect(q(".tavern-bindings-save").disabled).toBe(false)
  expect(dialog().querySelector("fieldset fieldset")).toBeNull()
  await press("返回")
  await press("继续编辑")
  expect(pick().value).toBe("spring")
  await press("返回")
  await press("放弃更改")
  expect(q<HTMLSelectElement>(".tavern-pack-version").value).toBe("spring")
  expect(service.TavernSetBindings).not.toHaveBeenCalled()
  await click("dialog header button")
  expect(dialog()).toBeNull()
})

it("lets the user return to the pack list while a global scope read is in flight", async () => {
  await mount(false)
  let finish!: (result: unknown) => void
  service.TavernBindings.mockReturnValueOnce(new Promise(resolve => (finish = resolve)))
  await click(".tavern-packs-open")
  await click(".tavern-bindings-global")
  await press("返回")
  finish({ token, bindings: [bound] })
  await tick()
  expect(service.TavernPacks).toHaveBeenCalledOnce()
  expect(q(".tavern-pack-entry")).not.toBeNull()
  expect(q(".tavern-binding-panel")).toBeNull()
  expect(dialog().querySelectorAll("fieldset")).toHaveLength(1)
})

it("previews only the pending chat scope and saves the same batch against the original token", async () => {
  await mount()
  const draft = q<HTMLTextAreaElement>("[aria-label=酒馆消息]")
  draft.value = "unsent"
  service.TavernPreviewBindings.mockResolvedValue({
    token: { ...token, revision: 3 },
    bindings: [
      { ...bound, issues: ["invalid_regex", "/private/path", "password=synthetic"], raw: "private document" },
    ],
  })
  await click(".tavern-bindings-chat")
  expect(service.TavernBindings).toHaveBeenCalledExactlyOnceWith(chatTarget)
  expect(dialog().textContent).toContain("世界书内容可能发送给模型")
  expect(dialog().textContent).toContain("包内剧情、状态和工具等声明不会执行")
  expect(q(".tavern-bindings-save").disabled).toBe(true)
  await click(".tavern-binding-add")
  expect(pick().value).toBe("summer")
  switchVersion("spring")
  await click(".tavern-bindings-preview")
  expect(service.TavernSetBindings).not.toHaveBeenCalled()
  expect(service.TavernPreviewBindings).toHaveBeenCalledExactlyOnceWith(chatTarget, token, [
    { kind: "create", clientKey: expect.any(String), packRef: first.ref, enabled: true },
  ])
  expect(dialog().textContent).toContain("当前范围预览 · 尚未保存")
  expect(dialog().textContent).toContain("2 本世界书和 4 条正则规则")
  expect(dialog().textContent).toContain("invalid_regex")
  expect(dialog().textContent).not.toMatch(/private|synthetic/)
  expect(dialog().querySelector("i")).toBeNull()
  await press("返回编辑")
  expect(pick().value).toBe("spring")
  service.TavernBindings.mockResolvedValue({
    token: { ...token, revision: 3 },
    bindings: [{ ...bound, books: 3 }],
  })
  const save = q(".tavern-bindings-save")
  save.click()
  save.click()
  await tick()
  expect(service.TavernSetBindings).toHaveBeenCalledExactlyOnceWith(
    chatTarget,
    token,
    expect.any(String),
    service.TavernPreviewBindings.mock.calls[0][2],
  )
  expect(service.TavernBindings).toHaveBeenCalledTimes(2)
  expect(dialog().textContent).toContain("3 本世界书")
  expect(q(".tavern-bindings-save").disabled).toBe(true)
  expect(service.TavernChat).toHaveBeenCalledTimes(2)
  expect(draft.value).toBe("unsent")
})

it("orders all saved IDs before creating new bindings and supports reset, switch, remove and restore", async () => {
  await mount()
  service.TavernBindings.mockResolvedValue({ token, bindings: [bound, deleted, second] })
  service.TavernPreviewBindings.mockResolvedValue({ token, bindings: [] })
  await click(".tavern-bindings-character")
  switchVersion("summer")
  await click(".tavern-binding-reset")
  expect(dialog().textContent).toContain("一次性记录和世界书计时")
  await click('dialog [aria-label="下移"]')
  expect(q(".tavern-binding strong").textContent).toBe("Forest")
  await press("移除")
  await click(".tavern-binding:last-child button")
  await click(".tavern-binding-toggle")
  await click(".tavern-binding-add")
  await click(".tavern-bindings-preview")
  expect(service.TavernPreviewBindings).toHaveBeenCalledExactlyOnceWith(
    { kind: "character", cardId: "host" },
    token,
    [
      { kind: "reorder", bindingIds: ["second", "deleted", "first"] },
      { kind: "remove", bindingId: "second" },
      { kind: "setEnabled", bindingId: "deleted", enabled: true },
      { kind: "setEnabled", bindingId: "deleted", enabled: false },
      { kind: "selectVersion", bindingId: "first", packVersion: "summer" },
      { kind: "resetOnce", bindingId: "first" },
      { kind: "create", clientKey: expect.any(String), packRef: newest.ref, enabled: true },
    ],
  )
})

it("keeps an unavailable binding until another version can be selected", async () => {
  await mount()
  service.TavernBindings.mockResolvedValue({ token, bindings: [{ ...deleted, unavailable: true }] })
  service.TavernPacks.mockResolvedValue([newest])
  await click(".tavern-bindings-character")
  expect(dialog().textContent).toContain("此版本不可用")
  await press("恢复")
  expect(q(".tavern-bindings-save").disabled).toBe(true)
  switchVersion("summer")
  await press("恢复")
  await press("保存")
  expect(service.TavernSetBindings.mock.calls[0][3]).toEqual([
    { kind: "selectVersion", bindingId: "deleted", packVersion: "summer" },
    { kind: "setEnabled", bindingId: "deleted", enabled: true },
  ])
})

it("replays an unanswered save exactly, then retries only reads if refresh fails", async () => {
  await mount()
  service.TavernSetBindings.mockRejectedValueOnce(new Error("/private/storage"))
  await click(".tavern-bindings-chat")
  await press("添加")
  await press("保存")
  expect(dialog().textContent).toContain("尚未确认保存结果")
  expect(dialog().textContent).not.toContain("/private/")
  service.TavernBindings.mockRejectedValueOnce(new Error("tavern/pack-storage")).mockResolvedValue({
    token,
    bindings: [bound],
  })
  await press("重试保存")
  expect(service.TavernSetBindings.mock.calls[1]).toEqual(service.TavernSetBindings.mock.calls[0])
  expect(dialog().textContent).toContain("无法读写玩法包")
  expect(q(".tavern-bindings-save")).toBeNull()
  await press("刷新")
  expect(service.TavernSetBindings).toHaveBeenCalledTimes(2)
  expect(dialog().textContent).toContain("2 本世界书")
})

it("invalidates a pending operation after an edit and reloads on revision conflict", async () => {
  await mount()
  service.TavernSetBindings.mockRejectedValueOnce(new Error("tavern/pack-storage")).mockRejectedValueOnce(
    new Error("tavern/pack-revision-conflict"),
  )
  await click(".tavern-bindings-chat")
  await press("添加")
  await press("保存")
  await press("停用")
  service.TavernBindings.mockResolvedValue({ token: { ...token, revision: 4 }, bindings: [second] })
  await press("保存")
  expect(service.TavernSetBindings.mock.calls[0][2]).not.toBe(service.TavernSetBindings.mock.calls[1][2])
  expect(dialog().textContent).toContain("玩法包已变更")
  expect(q(".tavern-binding strong").textContent).toBe("Forest")
  expect(q(".tavern-bindings-save").disabled).toBe(true)
})

it("keeps the draft on timer conflicts and ignores previews returned after disposal", async () => {
  await mount()
  service.TavernBindings.mockResolvedValue({ token, bindings: [bound] })
  service.TavernPreviewBindings.mockRejectedValueOnce(new Error("tavern/pack-timer-policy"))
  await click(".tavern-bindings-chat")
  switchVersion("summer")
  await press("预览更改")
  expect(dialog().textContent).toContain("持续或冷却")
  expect(pick().value).toBe("summer")
  await press("重置一次性记录")
  let finish!: (result: unknown) => void
  service.TavernPreviewBindings.mockReturnValueOnce(new Promise(resolve => (finish = resolve)))
  await press("预览更改")
  dispose?.()
  finish({ token, bindings: [bound] })
  await tick()
  expect(dialog()).toBeNull()
  expect(service.TavernSetBindings).not.toHaveBeenCalled()
})

it.each([
  ["timer-policy", "持续或冷却"],
  ["binding-missing", "找不到此绑定"],
  ["unavailable", "此版本不可用"],
  ["scope", "绑定范围无效"],
  ["edit", "绑定更改无效"],
])("localizes binding error %s", (code, message) => {
  expect(tavernError("tavern/pack-" + code)).toContain(message)
})

it("can disable a chat binding that prevents the transcript from opening", async () => {
  service.TavernChat.mockRejectedValueOnce(new Error("tavern/pack-invalid"))
  service.TavernBindings.mockResolvedValueOnce({
    token,
    bindings: [{ ...bound, regexes: 0, issues: ["invalid-regex-resource"] }],
  })
  await mount()
  await click(".tavern-bindings-recover")
  expect(service.TavernBindings).toHaveBeenCalledExactlyOnceWith(chatTarget)
  expect(dialog().textContent).toContain("invalid-regex-resource")
  await press("停用")
  await click(".tavern-bindings-save")
  expect(service.TavernSetBindings).toHaveBeenCalledExactlyOnceWith(chatTarget, token, expect.any(String), [
    { kind: "setEnabled", bindingId: bound.bindingId, enabled: false },
  ])
  expect(service.TavernChat).toHaveBeenCalledTimes(2)
  expect(service.TavernChat).toHaveBeenLastCalledWith("host", "chat")
  expect(q(".tavern-bindings-recover")).toBeNull()
  expect(q(".tavern-bindings-chat").closest("[hidden]")).toBeNull()
})
