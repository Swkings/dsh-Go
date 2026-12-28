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
  TavernImportPack: vi.fn(),
  TavernImportPackCast: vi.fn(),
  TavernImportPackMember: vi.fn(),
  TavernReadPackCast: vi.fn(),
  TavernExportPack: vi.fn(),
  TavernExportPackResource: vi.fn(),
  TavernRemovePack: vi.fn(),
}))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("../api", () => ({ api: {} }))
vi.mock("./live2d", () => ({ live2d: () => undefined }))
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => vi.fn() } }))

const pack = {
  ref: { installedPackId: "local", packVersion: "1" },
  externalPackId: "id-one",
  name: "<b>Bird</b>",
  availability: { domainId: "domain", revision: 3 },
  digest: "hash",
  issues: ["invalid_event"],
  resources: [
    { localId: "bird", kind: "castCard", entries: 0, path: "cast/<img>.json", issues: null },
    { localId: "index", kind: "lorebook", entries: 2, path: "books/a.json", issues: ["unsupported_regex"] },
  ],
  removed: false,
}
const previous = { ...pack, ref: { ...pack.ref, packVersion: "9" }, resources: null, issues: null }
const removed = { ...pack, removed: true, availability: { domainId: "domain", revision: 4 } }
const created = { card: { id: "child", name: "<i>Bird</i> password=sample-only" }, chats: [] }
const receipt = {
  ref: pack.ref,
  localCastId: "bird",
  fromManifest: false,
  characterId: created.card.id,
  historyPending: false,
}
const member = { localId: "bird", name: "<i>Finch</i> password=sample-only" }
const finch = { card: { id: "finch", name: "Finch" }, chats: [] }
const memberReceipt = { ...receipt, fromManifest: true, characterId: finch.card.id }
const cards = () => q<HTMLSelectElement>("[aria-label=选择角色]")
const q = <T extends HTMLElement = HTMLButtonElement>(selector: string) => document.querySelector<T>(selector)!
const dialog = () => q<HTMLDialogElement>("dialog")
const picker = () => q<HTMLSelectElement>(".tavern-pack-version")
const tick = () => vi.advanceTimersByTimeAsync(0)
async function click(selector: string) {
  q(selector).click()
  await tick()
}
async function press(text: string) {
  const button = [...dialog().querySelectorAll("button")].find(b => b.textContent === text)
  expect(button, text).toBeDefined()
  button!.click()
  await tick()
}
async function openPack() {
  await click(".tavern-packs-open")
  await click(".tavern-pack-entry")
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
async function mount() {
  const root = document.createElement("section")
  document.body.replaceChildren(root)
  dispose = tavern.mount(root, {} as ToolContext)
  await tick()
}
beforeEach(async () => {
  vi.useFakeTimers()
  service.TavernShelf.mockResolvedValue([])
  service.TavernPacks.mockResolvedValue([pack])
  service.TavernImportPackCast.mockImplementation(async (_, __, domainId, operationId) => ({
    ...receipt,
    domainId,
    operationId,
  }))
  await mount()
})
afterEach(() => {
  dispose?.()
  document.body.replaceChildren()
  vi.useRealTimers()
  vi.resetAllMocks()
})

it("groups by installation on an empty shelf and uses import order, not version numbers or names", async () => {
  const other = { ...pack, externalPackId: "id-two", ref: { ...pack.ref, installedPackId: "other" } }
  service.TavernPacks.mockResolvedValue([previous, pack, other])
  expect(service.TavernPacks).not.toHaveBeenCalled()
  await click(".tavern-packs-open")
  expect(service.TavernPacks).toHaveBeenCalledExactlyOnceWith(false)
  expect(dialog().querySelectorAll(".tavern-pack-entry")).toHaveLength(2)
  expect(dialog().textContent).toContain("2 个版本")
  expect(dialog().textContent).toContain("id-two")
  await click(".tavern-pack-entry")
  expect(service.TavernPacks).toHaveBeenLastCalledWith(true)
  expect(picker().value).toBe("1")
  expect(dialog().textContent).toContain("问题码 · invalid_event")
  expect(dialog().textContent).toContain("世界书 · books/a.json · 条目映射 · 2")
  expect(dialog().textContent).toContain("问题码 · unsupported_regex")
  expect(dialog().querySelector("img,b")).toBeNull()
  picker().selectedIndex = 1
  picker().dispatchEvent(new Event("change"))
  expect(picker().value).toBe("9")
  expect(dialog().querySelector(".tavern-pack-resource")).toBeNull()
  expect(dialog().textContent).not.toContain("invalid_event")
  await press("返回列表")
  expect(service.TavernPacks).toHaveBeenLastCalledWith(false)
})

it("distinguishes cancellation and reuse, opens the exact import and never repeats a write to refresh", async () => {
  service.TavernPacks.mockResolvedValueOnce(null)
    .mockRejectedValueOnce(new Error("tavern/pack-storage"))
    .mockResolvedValue([removed, previous])
  service.TavernImportPack.mockResolvedValueOnce(null)
    .mockResolvedValueOnce({ version: pack, reused: false })
    .mockResolvedValueOnce({ version: removed, reused: true })
  await click(".tavern-packs-open")
  expect(dialog().textContent).toContain("不会自动启用或创建角色")
  await press("导入玩法包")
  expect(dialog().textContent).toContain("暂无玩法包")
  expect(service.TavernPacks).toHaveBeenCalledOnce()
  await press("导入玩法包")
  expect(dialog().textContent).toContain("无法读写玩法包")
  await press("刷新")
  expect(service.TavernImportPack).toHaveBeenCalledTimes(2)
  expect(picker().value).toBe("1（已移除）")
  await press("返回列表")
  await press("导入玩法包")
  expect(dialog().textContent).toContain("此版本已导入，内容相同")
  expect(picker().value).toBe("1（已移除）")
  expect(service.TavernShelf).toHaveBeenCalledOnce()
})

it("reopens an imported version by its reference and leaves failed or cancelled exports unconfirmed", async () => {
  service.TavernImportPack.mockResolvedValue({ version: { ...previous, name: "Stale" }, reused: false })
  service.TavernExportPack.mockRejectedValueOnce(new Error("share/write"))
  service.TavernPacks.mockResolvedValueOnce([]).mockResolvedValue([previous, pack])
  await click(".tavern-packs-open")
  await press("导入玩法包")
  expect(dialog().textContent).toContain("玩法包已导入")
  expect(dialog().textContent).not.toContain("Stale")
  expect(picker().value).toBe("9")
  await press("导出原文件")
  await press("确认导出")
  expect(dialog().textContent).toContain("无法保存文件")
  expect(dialog().textContent).not.toContain("文件已保存")
  await press("取消")
  expect(service.TavernExportPack).toHaveBeenCalledExactlyOnceWith(previous.ref)
  expect(picker().value).toBe("9")
})

it("warns before either raw export and preserves removed resources without rendering unmasked metadata", async () => {
  const hidden = { ...removed, name: "password=sample-only" }
  service.TavernPacks.mockImplementation(async include => (include ? [hidden] : []))
  service.TavernExportPack.mockResolvedValue(false)
  service.TavernExportPackResource.mockResolvedValue(true)
  await click(".tavern-packs-open")
  await click("dialog input[type=checkbox]")
  expect(dialog().textContent).toContain("已移除")
  expect(dialog().textContent).not.toContain("sample-only")
  await click(".tavern-pack-entry")
  expect(dialog().textContent).not.toContain("移除此版本")
  await press("导出原文件")
  expect(dialog().textContent).toContain("隐私信息")
  expect(service.TavernExportPack).not.toHaveBeenCalled()
  await press("确认导出")
  expect(service.TavernExportPack).toHaveBeenCalledExactlyOnceWith(pack.ref)
  expect(dialog().textContent).not.toContain("文件已保存")
  await click("article:last-child .tavern-pack-export-resource")
  expect(dialog().textContent).toContain("books/a.json")
  expect(dialog().textContent).toContain("导出时不会遮挡")
  expect(dialog().textContent).not.toContain("sample-only")
  expect(service.TavernExportPackResource).not.toHaveBeenCalled()
  await press("确认导出")
  expect(service.TavernExportPackResource).toHaveBeenCalledExactlyOnceWith(pack.ref, "index")
  expect(dialog().textContent).toContain("文件已保存")
  await press("返回列表")
  expect(q<HTMLInputElement>("dialog input").checked).toBe(true)
})

it.each([true, false])(
  "refreshes the active transcript after withdrawal (acknowledged %s)",
  async acknowledged => {
    dispose?.()
    const room = {
      id: "chat",
      updatedAt: 1,
      user: "Ada",
      messages: [{ role: "assistant", content: "Original text" }],
      branches: [{ node: 1, choices: [] }],
    }
    service.TavernChat.mockResolvedValueOnce({
      ...room,
      branches: [{ ...room.branches[0], display: "Transformed text" }],
    }).mockResolvedValue(room)
    service.TavernShelf.mockResolvedValue([{ card: { id: "old", name: "Old" }, chats: [room] }])
    await mount()
    const message = q<HTMLTextAreaElement>("[aria-label=酒馆消息]")
    message.value = "unsent"
    expect(document.body.textContent).toContain("Transformed text")
    await openPack()
    await press("移除此版本")
    expect(dialog().textContent).toContain("世界书和正则规则将停止生效")
    if (!acknowledged) service.TavernRemovePack.mockRejectedValueOnce(new Error("reply lost"))
    service.TavernPacks.mockResolvedValue([removed])
    await press("确认移除")
    expect(document.body.textContent).not.toContain("Transformed text")
    expect(document.body.textContent).toContain("Original text")
    expect(message.value).toBe("unsent")
    expect(service.TavernChat).toHaveBeenCalledTimes(2)
  },
)

it("confirms removal against the displayed revision and re-reads even after a lost response", async () => {
  service.TavernRemovePack.mockRejectedValueOnce(new Error("/private/staging/file"))
    .mockRejectedValueOnce(new Error("tavern/pack-revision-conflict"))
    .mockResolvedValueOnce({ changed: true })
  await openPack()
  await press("移除此版本")
  expect(dialog().textContent).toContain("仍可查看、导出和选卡创建角色")
  expect(dialog().textContent).toContain("再次导入相同文件不会恢复显示")
  await press("取消")
  expect(service.TavernRemovePack).not.toHaveBeenCalled()
  await press("移除此版本")
  const confirm = q("dialog button.danger")
  confirm.click()
  confirm.click()
  await tick()
  expect(dialog().textContent).not.toContain("/private/")
  expect(service.TavernRemovePack).toHaveBeenCalledExactlyOnceWith(pack.ref, pack.availability, expect.any(String))
  const id = service.TavernRemovePack.mock.calls[0][2]
  const revised = { ...pack, availability: { ...pack.availability, revision: 4 } }
  service.TavernPacks.mockResolvedValue([revised])
  await press("移除此版本")
  await press("确认移除")
  expect(service.TavernRemovePack).toHaveBeenLastCalledWith(pack.ref, pack.availability, id)
  expect(dialog().textContent).toContain("玩法包已变更")
  service.TavernPacks.mockRejectedValueOnce(new Error("tavern/pack-storage")).mockResolvedValue([removed])
  await press("移除此版本")
  await press("确认移除")
  expect(service.TavernRemovePack).toHaveBeenLastCalledWith(
    pack.ref,
    revised.availability,
    expect.not.stringMatching(id),
  )
  await press("刷新")
  expect(service.TavernRemovePack).toHaveBeenCalledTimes(3)
  expect(picker().value).toContain("已移除")
  expect(dialog().textContent).not.toContain("移除此版本")
})

it("keeps late native results out of the next library and never falls back to another version", async () => {
  let finish!: (result: unknown) => void
  service.TavernImportPack.mockReturnValueOnce(new Promise(resolve => (finish = resolve)))
  await click(".tavern-packs-open")
  await press("导入玩法包")
  expect(q<HTMLFieldSetElement>("dialog fieldset").disabled).toBe(true)
  dialog().close()
  await click(".tavern-packs-open")
  finish({ version: previous, reused: false })
  await tick()
  expect(service.TavernPacks).toHaveBeenCalledTimes(2)
  service.TavernPacks.mockResolvedValue([previous])
  await click(".tavern-pack-entry")
  expect(dialog().textContent).toContain("找不到这个版本或资源")
  expect(picker()).toBeNull()
  await press("返回列表")
  expect(dialog().textContent).toContain("9")
})

it("requires explicit selection and confirmation of one castCard, even on removed versions", async () => {
  service.TavernPacks.mockImplementation(async include => (include ? [removed] : []))
  service.TavernShelf.mockResolvedValue([created])
  await click(".tavern-packs-open")
  await click("dialog input[type=checkbox]")
  await click(".tavern-pack-entry")
  expect(dialog().querySelectorAll(".tavern-pack-cast")).toHaveLength(1)
  await press("创建独立角色")
  expect(dialog().textContent).toContain("1（已移除）")
  expect(dialog().textContent).toContain("cast/<img>.json")
  expect(dialog().textContent).toContain("不会复制包内其他资源")
  await press("取消")
  expect(service.TavernImportPackCast).not.toHaveBeenCalled()
  await press("创建独立角色")
  const accept = q(".tavern-pack-cast-confirm")
  accept.click()
  accept.click()
  await tick()
  expect(service.TavernImportPackCast).toHaveBeenCalledExactlyOnceWith(
    pack.ref,
    "bird",
    "domain",
    expect.any(String),
  )
  expect(service.TavernReadPackCast).not.toHaveBeenCalled()
  expect(service.TavernShelf).toHaveBeenCalledTimes(2)
  expect(dialog().textContent).toContain("已创建独立角色「<i>Bird</i> password=••••••」")
  expect(document.body.textContent).not.toContain("sample-only")
  expect(dialog().querySelector("img,i")).toBeNull()
  expect(cards().value).toBe("child")
  dialog().close()
  await tick()
  expect(document.body.textContent).toContain("角色设定")
})

it("queries a lost response and resumes the original intent across dialog closes and domain rotation", async () => {
  service.TavernImportPackCast.mockRejectedValueOnce(new Error("/private/stage")).mockRejectedValueOnce(
    new Error("tavern/pack-storage"),
  )
  service.TavernReadPackCast.mockResolvedValueOnce(null).mockImplementationOnce(async (domainId, operationId) => ({
    ...receipt,
    domainId,
    operationId,
  }))
  service.TavernShelf.mockResolvedValue([created])
  await openPack()
  await press("创建独立角色")
  await press("确认创建")
  const id = service.TavernImportPackCast.mock.calls[0][3]
  expect(service.TavernReadPackCast).toHaveBeenCalledExactlyOnceWith("domain", id)
  expect(dialog().textContent).toContain("角色创建结果尚未确认")
  expect(dialog().textContent).not.toContain("/private/")
  expect(service.TavernShelf).toHaveBeenCalledOnce()
  dialog().close()
  service.TavernPacks.mockResolvedValue([{ ...pack, availability: { domainId: "new", revision: 1 } }])
  await openPack()
  await press("重试创建")
  expect(service.TavernImportPackCast).toHaveBeenLastCalledWith(pack.ref, "bird", "domain", id)
  expect(service.TavernReadPackCast).toHaveBeenLastCalledWith("domain", id)
  expect(dialog().textContent).toContain("已创建独立角色")
  expect(cards().value).toBe("child")
})

it("shows an adopted card while history is pending and retries history with the original ID", async () => {
  service.TavernImportPackCast.mockImplementationOnce(async (_, __, domainId, operationId) => ({
    ...receipt,
    domainId,
    operationId,
    historyPending: true,
  }))
  service.TavernShelf.mockResolvedValue([created])
  await openPack()
  await press("创建独立角色")
  await press("确认创建")
  expect(cards().value).toBe("child")
  expect(dialog().textContent).toContain("已创建独立角色")
  expect(dialog().textContent).toContain("导入历史尚未确认")
  await press("确认导入历史")
  expect(service.TavernImportPackCast.mock.calls[1]).toEqual(service.TavernImportPackCast.mock.calls[0])
  expect(dialog().textContent).not.toContain("导入历史尚未确认")
  expect(dialog().textContent).toContain("创建独立角色")
})

it("refreshes only the shelf after confirmation and preserves the active character and draft", async () => {
  dispose?.()
  const room = { id: "chat", messages: [], updatedAt: 1 }
  const current = { card: { id: "old", name: "Old" }, chats: [room] }
  service.TavernChat.mockResolvedValue(room)
  service.TavernShelf.mockResolvedValueOnce([current])
    .mockRejectedValueOnce(new Error("/private/stage"))
    .mockResolvedValueOnce([current])
    .mockResolvedValue([created, current])
  await mount()
  const message = q<HTMLTextAreaElement>("[aria-label=酒馆消息]")
  message.value = "unsent"
  await openPack()
  await press("创建独立角色")
  await press("确认创建")
  expect(dialog().textContent).toContain("暂时无法在角色架核对新角色")
  expect(dialog().textContent).not.toContain("/private/")
  await press("刷新角色架")
  expect(dialog().textContent).not.toContain("已创建独立角色")
  await press("刷新角色架")
  expect(dialog().textContent).toContain("已创建独立角色")
  dialog().close()
  await tick()
  expect(cards().options).toHaveLength(2)
  expect(cards().value).toBe("old")
  expect(message.value).toBe("unsent")
  expect(service.TavernChat).toHaveBeenCalledOnce()
  expect(service.TavernImportPackCast).toHaveBeenCalledOnce()
})

it("does not treat a rejected creation as an unanswered request", async () => {
  service.TavernImportPackCast.mockRejectedValueOnce(new Error("tavern/pack-operation-conflict"))
  await openPack()
  await press("创建独立角色")
  await press("确认创建")
  expect(dialog().textContent).toContain("操作标识已用于")
  expect(dialog().textContent).toContain("创建独立角色")
  expect(service.TavernReadPackCast).not.toHaveBeenCalled()
  expect(service.TavernShelf).toHaveBeenCalledOnce()
})

it("selects one manifest member from a removed version, separately from raw resources", async () => {
  const version = { ...removed, cast: [member, { localId: "other", name: "Other" }] }
  service.TavernPacks.mockImplementation(async include => (include ? [version] : []))
  service.TavernImportPackMember.mockImplementation(async (_, __, domainId, operationId) => ({
    ...memberReceipt,
    domainId,
    operationId,
  }))
  service.TavernShelf.mockResolvedValue([finch])
  await click(".tavern-packs-open")
  await click("dialog input[type=checkbox]")
  await click(".tavern-pack-entry")
  expect(dialog().textContent).toContain("清单角色 · 2")
  expect(dialog().textContent).toContain("包内资源 · 2")
  expect(dialog().querySelectorAll(".tavern-pack-member")).toHaveLength(2)
  expect(dialog().querySelectorAll(".tavern-pack-resource")).toHaveLength(2)
  expect(dialog().querySelector(".tavern-pack-member .tavern-pack-export-resource")).toBeNull()
  await click(".tavern-pack-member-create")
  expect(dialog().textContent).toContain("<i>Finch</i> password=••••••")
  expect(dialog().textContent).toContain("不复制素材或其他成员")
  expect(dialog().textContent).not.toContain("Other")
  expect(dialog().textContent).not.toContain("cast/<img>.json")
  expect(dialog().querySelector("i")).toBeNull()
  await press("取消")
  expect(service.TavernImportPackMember).not.toHaveBeenCalled()
  await click(".tavern-pack-member-create")
  await click(".tavern-pack-member-confirm")
  expect(service.TavernImportPackMember).toHaveBeenCalledExactlyOnceWith(
    pack.ref,
    "bird",
    "domain",
    expect.any(String),
  )
  expect(service.TavernImportPackCast).not.toHaveBeenCalled()
  expect(dialog().textContent).toContain("已创建独立角色「Finch」")
  expect(cards().value).toBe("finch")
})

it("keeps independent requests for same-ID manifest members and card resources", async () => {
  service.TavernPacks.mockResolvedValue([{ ...pack, cast: [member] }])
  service.TavernImportPackMember.mockRejectedValue(new Error("tavern/pack-storage"))
  service.TavernReadPackCast.mockResolvedValueOnce(null).mockImplementationOnce(async (domainId, operationId) => ({
    ...memberReceipt,
    domainId,
    operationId,
  }))
  service.TavernShelf.mockResolvedValueOnce([created]).mockResolvedValueOnce([created, finch])
  await openPack()
  await click(".tavern-pack-member-create")
  await click(".tavern-pack-member-confirm")
  const id = service.TavernImportPackMember.mock.calls[0][3]
  expect(service.TavernReadPackCast).toHaveBeenCalledExactlyOnceWith("domain", id)
  expect(q(".tavern-pack-member-create").textContent).toBe("重试创建")
  expect(q(".tavern-pack-cast").textContent).toBe("创建独立角色")
  await click(".tavern-pack-cast")
  expect(dialog().textContent).toContain("不会复制包内其他资源")
  await click(".tavern-pack-cast-confirm")
  expect(service.TavernImportPackCast.mock.calls[0][3]).not.toBe(id)
  expect(cards().value).toBe("child")
  await click(".tavern-pack-member-create")
  expect(service.TavernImportPackMember).toHaveBeenLastCalledWith(pack.ref, "bird", "domain", id)
  expect(service.TavernReadPackCast).toHaveBeenLastCalledWith("domain", id)
  expect(cards().value).toBe("finch")
  expect(cards().options).toHaveLength(2)
})

it("rejects a resource receipt returned by a manifest history lookup", async () => {
  service.TavernPacks.mockResolvedValue([{ ...pack, cast: [member] }])
  service.TavernImportPackMember.mockRejectedValue(new Error("tavern/pack-storage"))
  service.TavernReadPackCast.mockImplementation(async (domainId, operationId) => ({
    ...receipt,
    domainId,
    operationId,
  }))
  await openPack()
  await click(".tavern-pack-member-create")
  await click(".tavern-pack-member-confirm")
  expect(dialog().textContent).toContain("操作标识已用于")
  expect(service.TavernShelf).toHaveBeenCalledOnce()
  expect(dialog().textContent).not.toContain("已创建独立角色")
})

it.each([
  ["invalid", "玩法包格式无效"],
  ["book-identity", "世界书的标识冲突"],
  ["limit", "资源超出限制"],
  ["missing", "找不到这个版本或资源"],
  ["version-conflict", "已有不同内容"],
  ["revision-conflict", "玩法包已变更"],
  ["operation-conflict", "操作标识已用于"],
  ["storage", "无法读写玩法包"],
])("explains pack error %s", (code, message) => {
  expect(tavernError(new Error("tavern/pack-" + code))).toContain(message)
})
