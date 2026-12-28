// @vitest-environment jsdom
import { afterEach, beforeAll, beforeEach, expect, it, vi } from "vitest"
import type { ToolContext } from "../shell"
import { tavern } from "./tavern"

const service = vi.hoisted(() => ({
  TavernShelf: vi.fn(),
  TavernPersonas: vi.fn(async () => ({ personas: [], defaultPersonaId: "" })),
  TavernPackDraftSources: vi.fn(),
  TavernPackAuthorDrafts: vi.fn(),
  TavernPreviewPackDraft: vi.fn(),
  TavernExportPackDraft: vi.fn(),
  TavernImportPack: vi.fn(),
}))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("../api", () => ({ api: {} }))
vi.mock("./live2d", () => ({ live2d: () => undefined }))
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => vi.fn() } }))

const card = { id: "host", name: "Harbour" }
const book = { id: "private-book", name: "<i>Island</i> password=synthetic", entries: 2, active: true }
const result = { previewId: "private-preview", hasDefinition: true, resources: 0, entries: 0, issues: null }
const q = <T extends HTMLElement = HTMLButtonElement>(selector: string) => document.querySelector<T>(selector)!
const dialog = () => q<HTMLDialogElement>("dialog")
const tick = () => vi.advanceTimersByTimeAsync(0)
const open = () => click(".tavern-pack-draft-open")
const preview = () => click(".tavern-pack-draft-preview")
const save = () => q(".tavern-pack-draft-save")
async function click(selector: string) {
  q(selector).click()
  await tick()
}
function edit(selector: string, value: string) {
  const input = q<HTMLInputElement>(selector)
  input.value = value
  input.dispatchEvent(new Event("input"))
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
  service.TavernShelf.mockResolvedValue([{ card, chats: [] }])
  service.TavernPackDraftSources.mockResolvedValue([book])
  service.TavernPackAuthorDrafts.mockResolvedValue([])
  service.TavernPreviewPackDraft.mockResolvedValue(result)
  const root = document.createElement("section")
  document.body.replaceChildren(root)
  dispose = tavern.mount(root, {} as ToolContext)
  await tick()
})
afterEach(() => {
  dispose?.()
  document.body.replaceChildren()
  vi.useRealTimers()
  vi.resetAllMocks()
})

it("exports only the reviewed request without requiring a chat or installing the pack", async () => {
  expect(service.TavernPackDraftSources).not.toHaveBeenCalled()
  await open()
  expect(service.TavernPackDraftSources).toHaveBeenCalledExactlyOnceWith("host")
  expect(dialog().textContent).toContain("完整 dshgo 声明")
  expect(dialog().textContent).toContain("<i>Island</i>")
  expect(dialog().querySelector("i")).toBeNull()
  expect(q<HTMLInputElement>(".tavern-pack-draft-book").checked).toBe(false)
  expect(save().disabled).toBe(true)
  edit("[aria-label=玩法包标识]", "  Export  ")
  edit("[aria-label=版本]", "2")
  edit(".tavern-pack-draft-paths", "/hp\n/items~1bag\n\n/a b,cd")
  await click(".tavern-pack-draft-book")
  service.TavernPreviewPackDraft.mockResolvedValue({
    ...result,
    resources: 1,
    entries: 2,
    issues: ["dshgo_version"],
  })
  await preview()
  const request = service.TavernPreviewPackDraft.mock.calls[0][0]
  expect(request).toEqual({
    cardId: "host",
    packId: "Export",
    packVersion: "2",
    schemaRoots: ["/hp", "/items~1bag", "/a b,cd"],
    bookIds: ["private-book"],
  })
  expect(dialog().textContent).toContain("世界书 1 本 · 条目 2 条")
  expect(dialog().textContent).toContain("dshgo_version")
  expect(dialog().innerHTML).not.toMatch(/synthetic|private-/)
  expect(service.TavernExportPackDraft).not.toHaveBeenCalled()
  service.TavernExportPackDraft.mockResolvedValueOnce(false).mockResolvedValueOnce(true)
  await click(".tavern-pack-draft-save")
  expect(dialog().textContent).toContain("已取消")
  expect(dialog().textContent).not.toContain("已导出")
  await click(".tavern-pack-draft-save")
  expect(service.TavernExportPackDraft.mock.calls).toEqual([
    [request, result.previewId],
    [request, result.previewId],
  ])
  expect(service.TavernExportPackDraft.mock.calls[1][0]).toBe(request)
  expect(dialog().textContent).toContain("可在「玩法包」中导入")
  expect(service.TavernImportPack).not.toHaveBeenCalled()
})

it("binds the export to the chosen revision without mixing in checked books from the current card", async () => {
  service.TavernPackAuthorDrafts.mockResolvedValueOnce([
    { id: "private-id", revision: 4, changes: 7, updatedAt: 2000 },
    { id: "private-older", revision: 2, changes: 3, updatedAt: 1000 },
  ])
  await open()
  expect(service.TavernPackAuthorDrafts).toHaveBeenCalledWith("host")
  const source = q<HTMLSelectElement>(".tavern-pack-draft-source")
  const select = (index: number) => {
    source.selectedIndex = index
    source.dispatchEvent(new Event("change"))
  }
  expect(source.options[1].textContent).toContain("修订 4 · 7 项变更")
  expect(source.innerHTML).not.toContain("private-")
  await click(".tavern-pack-draft-book")
  await preview()
  expect(save().disabled).toBe(false)
  select(1)
  expect(save().disabled).toBe(true)
  expect(q(".tavern-pack-draft-book").closest("section")?.hidden).toBe(true)
  expect(dialog().textContent).toContain("不含当前角色卡和世界书")
  await preview()
  const request = service.TavernPreviewPackDraft.mock.lastCall![0]
  expect(request).toMatchObject({ cardId: "host", draftId: "private-id", draftRevision: 4, bookIds: [] })
  await click(".tavern-pack-draft-save")
  expect(service.TavernExportPackDraft).toHaveBeenCalledWith(request, result.previewId)
  select(2)
  expect(save().disabled).toBe(true)
  await preview()
  expect(service.TavernPreviewPackDraft.mock.lastCall![0]).toMatchObject({
    draftId: "private-older",
    draftRevision: 2,
  })
  select(0)
  expect(save().disabled).toBe(true)
  expect(q(".tavern-pack-draft-book").closest("section")?.hidden).toBe(false)
  await preview()
  expect(service.TavernPreviewPackDraft.mock.lastCall![0]).toEqual(
    service.TavernPreviewPackDraft.mock.calls[0][0],
  )
})

it("distinguishes omitted patches from the schema root and invalidates every option change", async () => {
  await open()
  service.TavernPreviewPackDraft.mockResolvedValueOnce({ ...result, issues: ["schema_roots_required"] })
  await preview()
  expect(service.TavernPreviewPackDraft.mock.calls[0][0]).toEqual({
    cardId: "host",
    packId: "Harbour",
    packVersion: "1",
    schemaRoots: [],
    bookIds: [],
  })
  expect(dialog().textContent).toContain("不会生成状态补丁")
  expect(dialog().textContent).toContain("schema_roots_required")
  await click(".tavern-pack-draft-root")
  expect(save().disabled).toBe(true)
  expect(q<HTMLTextAreaElement>(".tavern-pack-draft-paths").disabled).toBe(true)
  expect(dialog().textContent).not.toContain("不会生成状态补丁")
  await preview()
  expect(service.TavernPreviewPackDraft.mock.calls[1][0].schemaRoots).toEqual([""])
  await click(".tavern-pack-draft-book")
  expect(save().disabled).toBe(true)
  await preview()
  edit("[aria-label=版本]", "2")
  expect(save().disabled).toBe(true)
  await preview()
  edit("[aria-label=玩法包标识]", "  ")
  expect(save().disabled).toBe(true)
  expect(q(".tavern-pack-draft-preview").disabled).toBe(true)
})

it("ignores an earlier preview even when the edited paths return to their original value", async () => {
  await open()
  let finish!: (value: typeof result) => void
  service.TavernPreviewPackDraft.mockReturnValueOnce(new Promise(resolve => (finish = resolve)))
  await preview()
  edit(".tavern-pack-draft-paths", "/hp")
  edit(".tavern-pack-draft-paths", "")
  expect(save().disabled).toBe(true)
  await preview()
  finish({ ...result, previewId: "stale", hasDefinition: false, resources: 1 })
  await tick()
  expect(dialog().textContent).not.toContain("仅包含世界书")
  await click(".tavern-pack-draft-save")
  expect(service.TavernExportPackDraft.mock.calls[0][1]).toBe(result.previewId)
})

it("allows only one save at a time and ignores its reply after closing a book-only export", async () => {
  await open()
  await click(".tavern-pack-draft-book")
  service.TavernPreviewPackDraft.mockResolvedValue({ ...result, hasDefinition: false, resources: 1, entries: 2 })
  await preview()
  expect(dialog().textContent).toContain("仅包含世界书")
  let finish!: (saved: boolean) => void
  service.TavernExportPackDraft.mockReturnValueOnce(new Promise(resolve => (finish = resolve)))
  await click(".tavern-pack-draft-save")
  await click(".tavern-pack-draft-save")
  expect(service.TavernExportPackDraft).toHaveBeenCalledTimes(1)
  await click("dialog header button")
  await open()
  finish(true)
  await tick()
  expect(save().disabled).toBe(true)
  expect(dialog().textContent).not.toContain("已导出")
})

it("rejects empty packs, invalid paths and stale sources without displaying raw errors", async () => {
  service.TavernPackDraftSources.mockRejectedValueOnce(new Error("/private/source.json")).mockResolvedValue(null)
  await open()
  expect(dialog().textContent).not.toContain("private")
  await click("dialog > button")
  expect(dialog().textContent).toContain("暂无独立世界书")
  service.TavernPreviewPackDraft
    .mockResolvedValueOnce({ ...result, hasDefinition: false })
    .mockRejectedValueOnce(new Error("tavern/pack-draft-schema"))
    .mockRejectedValueOnce(new Error("tavern/pack-draft-empty"))
  await preview()
  expect(save().disabled).toBe(true)
  expect(dialog().textContent).toContain("至少选择一本世界书")
  await preview()
  expect(dialog().textContent).toContain("不能重复或相互包含")
  await preview()
  expect(dialog().textContent).toContain("至少选择一本世界书")
  await preview()
  service.TavernExportPackDraft.mockRejectedValueOnce(new Error("tavern/pack-draft-stale"))
  await click(".tavern-pack-draft-save")
  expect(dialog().textContent).toContain("请重新预览")
  expect(save().disabled).toBe(true)
  expect(q(".tavern-pack-draft-findings").hidden).toBe(true)
})
