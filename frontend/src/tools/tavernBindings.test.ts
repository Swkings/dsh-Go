// @vitest-environment jsdom
import { afterEach, beforeAll, beforeEach, expect, it, vi } from "vitest"
import { applyLanguage, tr } from "../i18n"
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
  TavernImportPackMember: vi.fn(),
  TavernImportPackCast: vi.fn(),
  TavernReadPackCast: vi.fn(),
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

it.each([
  ["en", "prompts from active sources", "separate permission"],
  ["es", "indicaciones de las fuentes activas", "un permiso aparte"],
  ["ja", "現在有効な提供元のプロンプト", "個別の許可"],
  ["ko", "현재 활성화된 출처의 프롬프트", "별도로 허용"],
  ["ru", "подсказки из активных источников", "отдельного разрешения"],
])("explains active prompts and state limits in %s using the existing setting", async (lang, prompt, limit) => {
  try {
    await applyLanguage(lang)
    await mount()
    await click(".tavern-bindings-character")
    const text = dialog().textContent
    expect(text).toContain(tr("角色卡状态"))
    expect(text).toContain(prompt)
    expect(text).toContain(limit)
    expect(text).not.toContain("{0}")
    expect(dialog().querySelector("input[type=checkbox]")).toBeNull()
  } finally {
    await applyLanguage("zh")
  }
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
  expect(dialog().textContent).toContain("包内脚本和自定义工具不会执行")
  expect(dialog().textContent).toContain("状态定义沿用「角色卡状态」的自动更新设置")
  expect(dialog().textContent).toContain("模型可能收到公开状态摘要和当前生效来源的提示")
  expect(dialog().textContent).toContain("规则可修改对话状态并发出通知")
  expect(dialog().textContent).toContain("使用公开状态的玩法包事件需在导演面板单独授权，可能影响剧情")
  expect(dialog().textContent).toContain("此组合不支持秘密槽、隐藏状态或跨来源事件引用")
  expect(dialog().textContent).toContain("已有对话不会自动补填缺失值")
  expect(dialog().textContent).toContain("存档无效或版本不兼容时，无法编辑状态")
  expect(dialog().textContent).toContain("开启自动导演后，完整回复可推进玩法包剧情。剧情条件使用本轮结算后的状态。关闭自动更新时使用已存值")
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
  expect(dialog().textContent).toContain("公开状态摘要和当前生效来源的提示")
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
  ["cast-invalid", "角色导入引用无效"],
  ["cast-missing", "找不到角色导入记录"],
  ["cast-pending", "角色导入尚未确认"],
  ["cast-mismatch", "角色导入来源与玩法包或成员不一致"],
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

const targets = ["first", "second"].map(bindingId => ({
  bindingId,
  name: "Harbour",
  scope: { kind: "character", targetId: "private-scope-id" },
}))
const crew = {
  ...first,
  cast: [{ localId: "captain", name: "<b>Ada</b> password=synthetic" }],
  resources: [{ localId: "captain", kind: "castCard", path: "private-file" }],
}
const castRef = { domainId: "private-domain", operationId: "private-op" }
const linked = {
  ...bound,
  aliases: { island: "second" },
  castImports: { captain: castRef },
}
const shelf = [
  { card: { id: "host", name: "Pilot" }, chats: [room] },
  { card: { id: "child", name: "Sailor password=synthetic" }, chats: [] },
]
const receipt = {
  ref: first.ref,
  localCastId: "captain",
  characterId: "child",
  fromManifest: true,
  historyPending: false,
}

async function alias(name: string, index: number) {
  q<HTMLInputElement>(".tavern-binding-alias-name").value = name
  q<HTMLSelectElement>(".tavern-binding-alias-target").selectedIndex = index
  await click(".tavern-binding-alias-apply")
}

it("previews saved links without a write and keeps receipt IDs and hidden data out of the DOM", async () => {
  await mount()
  const snapshot = { token, targets, bindings: [linked, second] }
  service.TavernBindings.mockResolvedValue(snapshot)
  service.TavernPreviewBindings.mockResolvedValue(snapshot)
  service.TavernReadPackCast.mockResolvedValue({ ...receipt, ...castRef })
  service.TavernShelf.mockResolvedValue(shelf)
  await click(".tavern-bindings-chat")
  expect(dialog().textContent).toContain("#second")
  expect(q(".tavern-bindings-save").disabled).toBe(true)
  await click(".tavern-bindings-preview")
  expect(service.TavernPreviewBindings).toHaveBeenCalledExactlyOnceWith(chatTarget, token, [])
  expect(dialog().textContent).toContain("当前范围预览 · 已保存")
  expect(dialog().textContent).toContain("别名 1 · 角色关联 1")
  expect(dialog().textContent).not.toMatch(/island|captain|private-/)
  await press("返回编辑")
  await click(".tavern-binding-links")
  expect(dialog().textContent).toContain("island → 角色玩法包 · Harbour · #second")
  expect(service.TavernReadPackCast).not.toHaveBeenCalled()
  await click(".tavern-binding-inspect")
  expect(service.TavernReadPackCast).toHaveBeenCalledExactlyOnceWith("private-domain", "private-op")
  expect(dialog().textContent).toContain("captain · Sailor password=•••••• · 清单角色 · spring")
  expect(dialog().innerHTML).not.toMatch(/private-|synthetic/)
  await click(".tavern-binding-alias-edit")
  await alias("island", 2)
  await press("返回编辑")
  expect(q(".tavern-bindings-save").disabled).toBe(true)
  expect(service.TavernSetBindings).not.toHaveBeenCalled()
})

it("edits aliases as literal names, removes stale mappings and sends explicit empty maps on clear", async () => {
  await mount()
  service.TavernBindings.mockResolvedValue({ token, targets, bindings: [linked] })
  service.TavernPreviewBindings.mockResolvedValue({ token, bindings: [] })
  await click(".tavern-bindings-chat")
  await click(".tavern-binding-links")
  for (const key of ["", "card", "self", "island"]) {
    await alias(key, 2)
    expect(dialog().textContent).toContain("保留名称")
  }
  await alias("password=synthetic", 1)
  expect(dialog().textContent).toContain("可能包含私密信息")
  await click(".tavern-binding-alias-edit")
  await alias("coast", 1)
  await alias("temporary", 1)
  await click(".tavern-binding-alias-remove")
  await alias("__proto__", 2)
  await click(".tavern-binding-unlink")
  await press("返回编辑")
  await press("预览更改")
  expect(service.TavernPreviewBindings.mock.calls[0][2]).toEqual([
    { kind: "setAliases", bindingId: "first", aliases: { temporary: "first", ["__proto__"]: "second" } },
    { kind: "setCastImports", bindingId: "first", imports: {} },
  ])
  expect(linked.aliases).toEqual({ island: "second" })
  expect(linked.castImports).toEqual({ captain: castRef })
  await press("返回编辑")
  await click(".tavern-binding-links")
  await click(".tavern-binding-alias-clear")
  await press("返回编辑")
  await press("保存")
  expect(service.TavernSetBindings.mock.calls[0][3]).toEqual([
    { kind: "setAliases", bindingId: "first", aliases: {} },
    { kind: "setCastImports", bindingId: "first", imports: {} },
  ])
})

it("creates only the confirmed manifest member and links the recovered receipt when saving the new row", async () => {
  await mount()
  const draft = q<HTMLTextAreaElement>("[aria-label=酒馆消息]")
  draft.value = "untouched"
  service.TavernPacks.mockResolvedValue([crew])
  service.TavernBindings.mockResolvedValue({ token, targets, bindings: [] })
  service.TavernShelf.mockResolvedValue(shelf)
  service.TavernImportPackMember.mockRejectedValue(new Error("private-native-file"))
  service.TavernReadPackCast.mockResolvedValueOnce(null).mockImplementationOnce(async (domainId, operationId) => ({
    ...receipt,
    domainId,
    operationId,
  }))
  await click(".tavern-packs-open")
  await click(".tavern-bindings-global")
  await click(".tavern-binding-add")
  await click(".tavern-binding-links")
  await alias("island", 2)
  await click(".tavern-binding-member-create")
  expect(dialog().textContent).toContain("放弃更改不会删除角色")
  expect(dialog().textContent).toContain("清单角色 · <b>Ada</b> password=••••••")
  expect(dialog().textContent).not.toMatch(/private-|synthetic/)
  expect(dialog().querySelector("b")).toBeNull()
  await press("取消")
  expect(service.TavernImportPackMember).not.toHaveBeenCalled()
  await click(".tavern-binding-member-create")
  await click(".tavern-binding-cast-confirm")
  expect(service.TavernImportPackMember).toHaveBeenCalledExactlyOnceWith(first.ref, "captain", "local", expect.any(String))
  expect(dialog().textContent).toContain("角色创建结果尚未确认")
  expect(q(".tavern-binding-unlink")).toBeNull()
  expect(service.TavernSetBindings).not.toHaveBeenCalled()
  const [, , domainId, operationId] = service.TavernImportPackMember.mock.calls[0]
  await press("重试创建")
  expect(service.TavernImportPackMember.mock.calls[1]).toEqual(service.TavernImportPackMember.mock.calls[0])
  expect(service.TavernReadPackCast).toHaveBeenLastCalledWith(domainId, operationId)
  expect(service.TavernImportPackCast).not.toHaveBeenCalled()
  expect(q<HTMLSelectElement>("[aria-label=选择角色]").options).toHaveLength(2)
  expect(q<HTMLSelectElement>("[aria-label=选择角色]").value).toBe("host")
  expect(draft.value).toBe("untouched")
  await press("返回编辑")
  expect(q(".tavern-binding-links").textContent).toContain("别名 1 · 角色关联 1")
  await press("保存")
  expect(service.TavernSetBindings.mock.calls[0][3]).toEqual([
    {
      kind: "create",
      clientKey: expect.any(String),
      packRef: first.ref,
      enabled: true,
      aliases: { island: "second" },
      castImports: { captain: { domainId, operationId } },
    },
  ])
})

it("waits for import history before replacing an existing link and keeps it across version switches", async () => {
  await mount()
  service.TavernPacks.mockResolvedValue([crew, newest])
  service.TavernBindings.mockResolvedValue({ token, targets, bindings: [linked] })
  service.TavernShelf.mockResolvedValue(shelf)
  service.TavernImportPackCast.mockImplementation(async (_, __, domainId, operationId) => ({
    ...receipt,
    fromManifest: false,
    domainId,
    operationId,
    historyPending: service.TavernImportPackCast.mock.calls.length === 1,
  }))
  await click(".tavern-bindings-chat")
  await click(".tavern-binding-links")
  await click(".tavern-binding-card-create")
  expect(dialog().textContent).toContain("将替换此编号的角色关联")
  await press("确认创建并关联")
  expect(dialog().textContent).toContain("导入历史尚未确认")
  await press("返回编辑")
  expect(q(".tavern-bindings-save").disabled).toBe(true)
  await click(".tavern-binding-links")
  await press("确认导入历史")
  expect(service.TavernImportPackCast.mock.calls[1]).toEqual(service.TavernImportPackCast.mock.calls[0])
  const [, , domainId, operationId] = service.TavernImportPackCast.mock.calls[0]
  await press("返回编辑")
  switchVersion("summer")
  service.TavernPreviewBindings.mockResolvedValue({
    token,
    bindings: [{ ...linked, issues: ["cast_source_version_mismatch"] }],
  })
  await press("预览更改")
  expect(service.TavernPreviewBindings.mock.calls[0][2]).toEqual([
    { kind: "selectVersion", bindingId: "first", packVersion: "summer" },
    { kind: "setCastImports", bindingId: "first", imports: { captain: { domainId, operationId } } },
  ])
  expect(dialog().textContent).toContain("cast_source_version_mismatch")
  await press("返回编辑")
  await click(".tavern-binding-links")
  await click(".tavern-binding-cast-clear")
  await press("返回编辑")
  await press("保存")
  expect(service.TavernSetBindings.mock.calls[0][3].at(-1)).toEqual({
    kind: "setCastImports",
    bindingId: "first",
    imports: {},
  })
})

async function mountWithPendingMember(binding: typeof bound) {
  await mount()
  service.TavernPacks.mockResolvedValue([crew])
  service.TavernBindings.mockResolvedValue({ token, targets, bindings: [binding] })
  service.TavernShelf.mockRejectedValueOnce(new Error("offline")).mockResolvedValue(shelf)
  service.TavernImportPackMember.mockImplementation(async (_, __, domainId, operationId) => ({
    ...receipt,
    domainId,
    operationId,
  }))
}

async function saveRecoveredMember() {
  await press("确认继续并关联")
  await press("返回编辑")
  await press("保存")
  expect(service.TavernImportPackMember).toHaveBeenCalledTimes(1)
  const [, , domainId, operationId] = service.TavernImportPackMember.mock.calls[0]
  expect(service.TavernSetBindings.mock.calls[0][3]).toEqual([
    { kind: "setCastImports", bindingId: "first", imports: { captain: { domainId, operationId } } },
  ])
}

it("requires confirmation before linking a standalone import recovered by a shelf refresh", async () => {
  await mountWithPendingMember(linked)
  await click(".tavern-packs-open")
  await click(".tavern-pack-entry")
  await click(".tavern-pack-member-create")
  await click(".tavern-pack-member-confirm")
  await click("dialog header button")
  await click(".tavern-bindings-chat")
  await click(".tavern-binding-links")
  await press("刷新角色架")
  expect(dialog().textContent).toContain("将替换此编号的角色关联")
  expect(dialog().textContent).toContain("若角色已创建，将使用该角色，不会重复创建")
  expect(dialog().textContent).not.toContain("角色会立即创建")
  await press("取消")
  await press("返回编辑")
  expect(q(".tavern-bindings-save").disabled).toBe(true)
  await click(".tavern-binding-links")
  await press("刷新角色架")
  await saveRecoveredMember()
})

it("requires a new confirmation when retrying for another binding or as a standalone import", async () => {
  await mount()
  service.TavernPacks.mockResolvedValue([crew])
  service.TavernBindings.mockResolvedValue({ token, bindings: [bound, { ...linked, bindingId: "second" }] })
  service.TavernShelf.mockResolvedValue(shelf)
  service.TavernImportPackCast.mockRejectedValueOnce(new Error("offline")).mockImplementation(
    async (_, __, domainId, operationId) => ({ ...receipt, fromManifest: false, domainId, operationId }),
  )
  service.TavernReadPackCast.mockResolvedValue(null)
  await click(".tavern-bindings-chat")
  await click(".tavern-binding-links")
  await click(".tavern-binding-card-create")
  await press("确认创建并关联")
  await press("返回编辑")
  await click(".tavern-binding:nth-of-type(2) .tavern-binding-links")
  await press("重试创建")
  expect(dialog().textContent).toContain("确认继续并关联")
  expect(dialog().textContent).toContain("将替换此编号的角色关联")
  expect(service.TavernImportPackCast).toHaveBeenCalledTimes(1)
  await press("取消")
  await click("dialog header button")
  await click(".tavern-packs-open")
  await click(".tavern-pack-entry")
  await press("重试创建")
  expect(service.TavernImportPackCast).toHaveBeenCalledTimes(1)
  await press("继续独立导入")
  expect(service.TavernImportPackCast.mock.calls[1]).toEqual(service.TavernImportPackCast.mock.calls[0])
  expect(service.TavernSetBindings).not.toHaveBeenCalled()
})

it("asks again if the same binding gained a different link while an import was unconfirmed", async () => {
  await mountWithPendingMember(bound)
  service.TavernImportPackCast.mockImplementation(async (_, __, domainId, operationId) => ({
    ...receipt,
    fromManifest: false,
    domainId,
    operationId,
  }))
  await click(".tavern-bindings-chat")
  await click(".tavern-binding-links")
  await click(".tavern-binding-member-create")
  await press("确认创建并关联")
  await click(".tavern-binding-card-create")
  await press("确认创建并关联")
  await press("刷新角色架")
  expect(dialog().textContent).toContain("将替换此编号的角色关联")
  await saveRecoveredMember()
})
