// @vitest-environment jsdom
import { afterEach, beforeAll, beforeEach, expect, it, vi } from "vitest"
import { applyLanguage, languages, tr } from "../i18n"
import type { ToolContext } from "../shell"
import { tavern } from "./tavern"

const service = vi.hoisted(() => ({
  TavernShelf: vi.fn(),
  TavernPersonas: vi.fn(async () => ({ personas: [], defaultPersonaId: "" })),
  TavernPackDraftSources: vi.fn(),
  TavernPackAuthorDrafts: vi.fn(),
  TavernSaveAuthorCard: vi.fn(),
  TavernSaveCardAuthorBook: vi.fn(),
  TavernPreviewPackDraft: vi.fn(),
  TavernExportPackDraft: vi.fn(),
}))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("../api", () => ({ api: {} }))
vi.mock("./live2d", () => ({ live2d: () => undefined }))
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => vi.fn() } }))

const host = { card: { id: "host", name: "Harbour" }, chats: [] }
const created = { card: { id: "copy", name: "<b>Harbour</b> password=sample-only" }, chats: [] }
const book = { id: "private-book", name: "Atlas token=sample-only", entries: 4 }
const draft = {
  id: "private-multi",
  multiple: true,
  revision: 7,
  updatedAt: 2000,
  changes: 3,
  hasDefinition: false,
  canSaveCard: true,
  saveBookIds: [book.id],
  books: [{ ...book, id: "private-dependency", name: "Dependent" }, book],
}
const q = <T extends HTMLElement = HTMLButtonElement>(selector: string) => document.querySelector<T>(selector)!
const dialog = () => q<HTMLDialogElement>("dialog")
const cards = () => q<HTMLSelectElement>("[aria-label=选择角色]")
const agree = () => q(".tavern-author-confirm")
const saveCard = ".tavern-author-save-card"
const saveBook = ".tavern-author-save-book"
const tick = () => vi.advanceTimersByTimeAsync(0)
const select = (index: number) => {
  const control = q<HTMLSelectElement>(".tavern-pack-draft-source")
  control.selectedIndex = index
  control.dispatchEvent(new Event("change"))
}
async function open() {
  q(".tavern-pack-draft-open").click()
  await tick()
  expect(q(saveCard)).toBeNull()
  expect(q(saveBook)).toBeNull()
  select(1)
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
  service.TavernShelf.mockResolvedValue([host])
  service.TavernPackDraftSources.mockResolvedValue([])
  service.TavernPackAuthorDrafts.mockResolvedValue([draft])
  const root = document.createElement("section")
  document.body.replaceChildren(root)
  dispose = tavern.mount(root, {} as ToolContext)
  await tick()
})
afterEach(() => {
  dispose?.()
  vi.resetAllMocks()
  vi.useRealTimers()
  document.body.replaceChildren()
})

it("requires consent to copy a card without a gameplay definition and retries only the shelf lookup", async () => {
  const input = q<HTMLTextAreaElement>("[aria-label=酒馆消息]")
  input.value = "unfinished"
  service.TavernPackAuthorDrafts.mockResolvedValueOnce([{ ...draft, books: null, saveBookIds: null }])
  service.TavernSaveAuthorCard.mockResolvedValue(created.card.id)
  service.TavernShelf.mockResolvedValueOnce([host]).mockResolvedValueOnce([host, created])
  await open()
  q(saveCard).click()
  const notice = q(".tavern-author-review").textContent
  for (const term of [
    "Harbour",
    "修订 7",
    "角色卡 JSON",
    "内联内容",
    "外部媒体",
    "聊天",
    "授权",
    "原卡和草稿保持不变",
  ])
    expect(notice).toContain(term)
  expect(document.activeElement).toBe(q(".tavern-author-cancel"))
  const retired = agree()
  q(".tavern-author-cancel").click()
  q(saveCard).click()
  retired.click()
  expect(service.TavernSaveAuthorCard).not.toHaveBeenCalled()
  agree().click()
  agree().click()
  await tick()
  expect(service.TavernSaveAuthorCard).toHaveBeenCalledExactlyOnceWith("host", draft.id, draft.revision)
  expect(agree().textContent).toBe("刷新角色架")
  expect(cards().options).toHaveLength(1)
  agree().click()
  await tick()
  expect(service.TavernSaveAuthorCard).toHaveBeenCalledOnce()
  expect(cards().options).toHaveLength(2)
  expect(cards().options[1].value).toBe(created.card.id)
  expect(cards().value).toBe("host")
  expect(input.value).toBe("unfinished")
  expect(q(".tavern-author-result").textContent).toContain("已创建独立角色")
  expect(dialog().innerHTML).not.toMatch(/private-|sample-only|<b>/)
  expect(service.TavernPreviewPackDraft).not.toHaveBeenCalled()
  expect(service.TavernExportPackDraft).not.toHaveBeenCalled()
})

it("saves just the allowed book, independently of export choices, and reads it back as an unchecked local source", async () => {
  service.TavernSaveCardAuthorBook.mockResolvedValue({
    ...book,
    id: "private-saved",
    active: false,
    embedded: false,
  })
  await open()
  q(".tavern-pack-draft-book").click()
  expect(dialog().querySelectorAll(saveBook)).toHaveLength(1)
  q(saveBook).click()
  const review = q(".tavern-author-review")
  expect(review.textContent).toContain("Atlas")
  expect(review.textContent).toContain("原书和草稿保持不变")
  expect(review.textContent).toContain("手动启用")
  expect(review.textContent).not.toContain("Dependent")
  expect(dialog().innerHTML).not.toMatch(/private-|sample-only/)
  expect(service.TavernSaveCardAuthorBook).not.toHaveBeenCalled()
  agree().click()
  agree().click()
  await tick()
  expect(service.TavernSaveCardAuthorBook).toHaveBeenCalledExactlyOnceWith(
    "host",
    draft.id,
    draft.revision,
    book.id,
  )
  expect(q(".tavern-author-result").textContent).toContain("已另存为未启用的新书，共 4 条")
  expect(service.TavernSaveAuthorCard).not.toHaveBeenCalled()
  select(0)
  expect(q<HTMLInputElement>(".tavern-pack-draft-book").checked).toBe(false)
  expect(q(saveBook)).toBeNull()
  select(1)
  const boxes = dialog().querySelectorAll<HTMLInputElement>(".tavern-pack-draft-book")
  expect([...boxes].map(b => b.checked)).toEqual([true, false])
})

it("does not invent copy permissions for other revisions or retain a confirmation across source changes", async () => {
  service.TavernPackAuthorDrafts.mockResolvedValueOnce([
    draft,
    { ...draft, id: "other", canSaveCard: false, saveBookIds: [] },
  ])
  await open()
  q(saveCard).click()
  const retired = agree()
  select(2)
  retired.click()
  expect(q(saveBook)).toBeNull()
  expect(q(saveCard)).toBeNull()
  expect(service.TavernSaveAuthorCard).not.toHaveBeenCalled()
  q(".tavern-pack-draft-book").click()
  expect(q(".tavern-pack-draft-preview").disabled).toBe(false)
})

it("masks uncertain writes and never automatically retries or updates a different dialog", async () => {
  service.TavernSaveCardAuthorBook.mockRejectedValueOnce(new Error("private-write-error"))
  service.TavernSaveAuthorCard.mockRejectedValueOnce(new Error("tavern/pack-draft-stale"))
  await open()
  q(saveBook).click()
  agree().click()
  await tick()
  expect(dialog().textContent).toContain("避免重复创建")
  expect(dialog().textContent).not.toContain("private-write-error")
  agree().click()
  expect(service.TavernSaveCardAuthorBook).toHaveBeenCalledOnce()
  q(".tavern-author-cancel").click()
  q(saveCard).click()
  agree().click()
  await tick()
  expect(dialog().textContent).toContain("已更改")
  q(".tavern-author-cancel").click()
  let finish!: (id: string) => void
  service.TavernSaveAuthorCard.mockReturnValueOnce(
    new Promise(resolve => {
      finish = resolve
    }),
  )
  q(saveCard).click()
  agree().click()
  dialog().close()
  await open()
  finish(created.card.id)
  await tick()
  expect(service.TavernShelf).toHaveBeenCalledOnce()
  expect(q(".tavern-author-result").textContent).toBe("")
})

it("localizes both save actions and a stale revision in each language", async () => {
  service.TavernSaveAuthorCard.mockRejectedValue(new Error("tavern/pack-draft-stale"))
  try {
    for (const code of Object.keys(languages)) {
      await applyLanguage(code)
      await open()
      expect(q(saveCard).textContent).toBe(tr("另存为新角色"))
      expect(q(saveBook).textContent).toBe(tr("另存为新书"))
      q(saveCard).click()
      expect(agree().textContent).toBe(tr("确认另存"))
      agree().click()
      await tick()
      expect(q(".tavern-author-review [role=alert]").textContent).toBe(tr("草稿已更改，请重新打开并核对修订。"))
      dialog().close()
    }
  } finally {
    await applyLanguage("zh")
  }
})
