// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import type { Card } from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { applyLanguage, languages, tr } from "../i18n"
import { modal } from "../ui"
import { packDraft } from "./tavernPackDraft"

const service = vi.hoisted(() => ({
  TavernPackDraftSources: vi.fn(),
  TavernPackAuthorDrafts: vi.fn(),
  TavernPreviewPackDraft: vi.fn(),
  TavernExportPackDraft: vi.fn(),
  TavernSaveAuthorCard: vi.fn(),
}))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("../api", () => ({ api: {} }))

const book = { id: "private-book", name: "Removed title", entries: 932 }
const draft = {
  id: "private-draft",
  revision: 7,
  changes: 3,
  updatedAt: 1000,
  hasDefinition: true,
  multiple: true,
  canSaveCard: true,
  saveBookIds: [book.id],
  books: [book],
  changeOptions: [
    { kind: "other", operation: "set", dependsOn: [] },
    { kind: "definition", operation: "remove", dependsOn: [1, 1] },
    { kind: "book", book: 1, operation: "set", dependsOn: [2] },
  ],
}
const result = { previewId: "private-preview", resources: 0, entries: 0, hasDefinition: true, issues: null }
let dialog: HTMLDialogElement
const q = <T extends HTMLElement = HTMLButtonElement>(selector: string) => dialog.querySelector<T>(selector)!
const changes = () => dialog.querySelectorAll<HTMLInputElement>(".tavern-pack-draft-change")
const preview = () => q(".tavern-pack-draft-preview")
const save = () => q(".tavern-pack-draft-save")
const findings = () => q(".tavern-pack-draft-findings")
const tick = () => vi.advanceTimersByTimeAsync(0)
function source(i: number) {
  const input = q<HTMLSelectElement>(".tavern-pack-draft-source")
  input.selectedIndex = i
  input.dispatchEvent(new Event("change"))
}
function mode(value: string) {
  const input = q<HTMLSelectElement>(".tavern-pack-draft-mode")
  input.value = value
  input.dispatchEvent(new Event("change"))
}
async function open() {
  dialog = modal("Export")
  dialog.showModal = () => {
    dialog.open = true
  }
  packDraft(dialog, { id: "host", name: "Harbour" } as Card, vi.fn())
  await tick()
  source(1)
}
beforeEach(() => {
  vi.useFakeTimers()
  service.TavernPackDraftSources.mockResolvedValue([])
  service.TavernPackAuthorDrafts.mockResolvedValue([draft])
  service.TavernPreviewPackDraft.mockResolvedValue(result)
  service.TavernExportPackDraft.mockResolvedValue(true)
})
afterEach(() => {
  document.body.replaceChildren()
  vi.useRealTimers()
  vi.resetAllMocks()
})

it("keeps full-draft and Save As behavior separate from exporting the original baseline", async () => {
  await open()
  expect(q<HTMLSelectElement>(".tavern-pack-draft-mode").value).toBe("full")
  expect(dialog.textContent).toContain(book.name)
  const oldCard = q(".tavern-author-save-card")
  const oldBook = q(".tavern-author-save-book")
  expect(oldBook).not.toBeNull()
  preview().click()
  await tick()
  expect(service.TavernPreviewPackDraft).toHaveBeenCalledExactlyOnceWith({
    cardId: "host",
    draftId: draft.id,
    draftRevision: 7,
    packId: "Harbour",
    packVersion: "1",
    bookIds: [],
    schemaRoots: [],
  })
  expect(save().disabled).toBe(false)
  mode("base")
  expect(save().disabled).toBe(true)
  expect(findings().textContent).toBe("")
  expect(dialog.textContent).toContain("已删除或修改前的私密信息")
  expect(dialog.textContent).toContain("另存角色或世界书请切回整稿")
  expect(q(".tavern-author-save-card,.tavern-author-save-book")).toBeNull()
  oldCard.click()
  oldBook.click()
  expect(q(".tavern-author-review")).toBeNull()
  q(".tavern-pack-draft-book").click()
  service.TavernPreviewPackDraft.mockResolvedValueOnce({
    ...result,
    appliedChanges: 0,
    resources: 1,
    entries: 2,
    issues: ["private-issue"],
  })
  preview().click()
  await tick()
  const request = service.TavernPreviewPackDraft.mock.lastCall![0]
  expect(request).toMatchObject({ selectChanges: true, changeNumbers: [], bookIds: [book.id] })
  expect(findings().textContent).toContain("原始基线")
  expect(findings().textContent).toContain("世界书 1 本 · 条目 2 条")
  expect(dialog.innerHTML).not.toMatch(/private-|Removed title|932/)
  save().click()
  await tick()
  expect(service.TavernExportPackDraft).toHaveBeenCalledExactlyOnceWith(request, result.previewId)
  mode("full")
  expect(q(".tavern-author-save-card")).not.toBeNull()
  expect(q(".tavern-author-save-book")).not.toBeNull()
  expect(service.TavernSaveAuthorCard).not.toHaveBeenCalled()
})

it("requires explicit dependencies, invalidates late results, and never sends a cancelled change", async () => {
  await open()
  mode("custom")
  expect(preview().disabled).toBe(true)
  expect(dialog.textContent).toContain("变更 2 · 玩法声明 · 删除")
  expect(dialog.textContent).toContain("需要变更 1")
  expect(dialog.textContent).toContain("变更 3 · 世界书 1")
  changes()[2].click()
  changes()[1].click()
  expect(preview().disabled).toBe(true)
  expect(changes()[0].checked).toBe(false)
  expect(dialog.textContent).toContain("请勾选所需的前置变更")
  changes()[0].click()
  let resolve!: (result: object) => void
  service.TavernPreviewPackDraft.mockReturnValueOnce(
    new Promise(finish => {
      resolve = finish
    }),
  )
  preview().click()
  expect(service.TavernPreviewPackDraft.mock.lastCall![0].changeNumbers).toEqual([1, 2, 3])
  changes()[1].click()
  resolve({ ...result, appliedChanges: 3 })
  await tick()
  expect(preview().disabled).toBe(true)
  expect(save().disabled).toBe(true)
  expect(findings().textContent).toBe("")
  changes()[2].click()
  service.TavernPreviewPackDraft.mockResolvedValueOnce({ ...result, appliedChanges: 1 })
  preview().click()
  await tick()
  expect(findings().textContent).toContain("已核对 1 项变更")
  expect(dialog.innerHTML).not.toMatch(/private-|Removed title|932/)
  save().click()
  await tick()
  expect(service.TavernExportPackDraft.mock.lastCall![0]).toMatchObject({
    selectChanges: true,
    changeNumbers: [1],
  })
})

it("lets the actual preview decide whether an older baseline has definitions and remembers each source separately", async () => {
  service.TavernPackAuthorDrafts.mockResolvedValueOnce([
    { ...draft, hasDefinition: false },
    { ...draft, id: "private-B" },
  ])
  await open()
  expect(preview().disabled).toBe(true)
  mode("base")
  q(".tavern-pack-draft-root").click()
  service.TavernPreviewPackDraft.mockResolvedValueOnce({ ...result, appliedChanges: 0 })
  preview().click()
  await tick()
  expect(service.TavernPreviewPackDraft.mock.lastCall![0]).toMatchObject({ schemaRoots: [""], changeNumbers: [] })
  expect(save().disabled).toBe(false)
  source(2)
  expect(save().disabled).toBe(true)
  expect(q<HTMLSelectElement>(".tavern-pack-draft-mode").value).toBe("full")
  mode("custom")
  changes()[0].click()
  source(1)
  expect(q<HTMLSelectElement>(".tavern-pack-draft-mode").value).toBe("base")
  source(2)
  expect([...changes()].map(input => input.checked)).toEqual([true, false, false])
})

it("blocks missing or inconsistent acknowledgements and stale selections without falling back to a full export", async () => {
  await open()
  mode("base")
  service.TavernPreviewPackDraft.mockResolvedValueOnce(result)
    .mockResolvedValueOnce({ ...result, appliedChanges: 1 })
    .mockRejectedValueOnce(new Error("tavern/pack-draft-selection"))
    .mockRejectedValueOnce(new Error("private-source"))
  for (let i = 0; i < 4; i++) {
    preview().click()
    await tick()
    expect(save().disabled).toBe(true)
    expect(dialog.innerHTML).not.toMatch(/private-|Removed title/)
    expect(service.TavernPreviewPackDraft.mock.lastCall![0]).toMatchObject({
      selectChanges: true,
      changeNumbers: [],
    })
    save().click()
  }
  expect(service.TavernPreviewPackDraft).toHaveBeenCalledTimes(4)
  expect(service.TavernExportPackDraft).not.toHaveBeenCalled()
  mode("unknown")
  expect(preview().disabled).toBe(true)
})

it("does not render or export malformed history metadata", async () => {
  service.TavernPackAuthorDrafts.mockResolvedValueOnce([
    {
      ...draft,
      changeOptions: [
        { ...draft.changeOptions[0], operation: "private-operation" },
        ...draft.changeOptions.slice(1),
      ],
    },
  ])
  await open()
  expect(dialog.innerHTML).not.toMatch(/private-|Removed title/)
  expect(dialog.textContent).toContain("无法核对所选变更")
  expect(preview().disabled).toBe(true)
  preview().click()
  expect(service.TavernPreviewPackDraft).not.toHaveBeenCalled()
})

it("shows localized, numbered changes and dependency guidance in every language", async () => {
  try {
    for (const code of Object.keys(languages)) {
      await applyLanguage(code)
      await open()
      mode("custom")
      changes()[2].click()
      expect(dialog.textContent).toContain(tr("需要变更 {0}", 2))
      expect(dialog.textContent).toContain(tr("请勾选所需的前置变更，或取消依赖它的变更。"))
      dialog.remove()
    }
  } finally {
    await applyLanguage("zh")
  }
})
