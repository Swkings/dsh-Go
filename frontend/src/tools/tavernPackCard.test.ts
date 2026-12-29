// @vitest-environment jsdom
import { afterEach, beforeAll, beforeEach, expect, it, vi } from "vitest"
import { applyLanguage, languages, tr } from "../i18n"
import type { ToolContext } from "../shell"
import { tavern } from "./tavern"
import { tavernError } from "./tavernError"

const service = vi.hoisted(() => ({
  TavernShelf: vi.fn(),
  TavernChat: vi.fn(),
  TavernPersonas: vi.fn(async () => ({ personas: [], defaultPersonaId: "" })),
  TavernPackCardSources: vi.fn(),
  TavernPreviewPackCard: vi.fn(),
  TavernExportPackCard: vi.fn(),
  TavernExportCard: vi.fn(),
}))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("../api", () => ({ api: {} }))
vi.mock("./live2d", () => ({ live2d: () => undefined }))
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => vi.fn() } }))

const room = { id: "private-chat", updatedAt: 1, messages: [] }
const book = { id: "private-book", kind: "lorebook", scope: "global", entries: 3, required: false }
const regex = { id: "private-rule", kind: "regex", scope: "character", entries: 2, required: false }
const image = { id: "private-image", kind: "asset", scope: "chat", entries: 0, required: true }
const cast = { id: "private-cast", kind: "cast", scope: "character", entries: 2, required: true }
const shared = { ...image, scope: "global", imageUse: "shared" }
const portrait = { ...image, scope: "character", id: "private-portrait", imageUse: "cast" }
const source = { sourceId: "private-source", definitions: 1, cardMedia: false, offers: [book, regex] }
const chatSource = {
  sourceId: "private-chat-source",
  definitions: 2,
  cardMedia: true,
  offers: [book, regex, image],
}
const preview = {
  previewId: "private-preview",
  definitions: 1,
  books: 0,
  entries: 0,
  regexes: 0,
  images: 0,
  cast: 0,
}
const q = <T extends HTMLElement = HTMLButtonElement>(s: string) => document.querySelector<T>(s)!
const dialog = () => q<HTMLDialogElement>(".tavern-pack-card")
const choices = () => dialog().querySelectorAll<HTMLInputElement>(".tavern-pack-card-resource")
const scope = () => q<HTMLInputElement>(".tavern-pack-card-chat")
const check = () => q(".tavern-pack-card-preview")
const save = () => q(".tavern-pack-card-save")
const tick = () => vi.advanceTimersByTimeAsync(0)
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
  service.TavernPackCardSources.mockResolvedValue(source)
  service.TavernPreviewPackCard.mockResolvedValue(preview)
  service.TavernExportPackCard.mockResolvedValue(true)
})
async function open(mode: "solo" | "group" | "none" = "solo") {
  const root = document.createElement("section")
  document.body.replaceChildren(root)
  service.TavernShelf.mockResolvedValue([
    { card: { id: "private-card", name: "Pilot" }, chats: mode === "none" ? [] : [room] },
  ])
  service.TavernChat.mockResolvedValue(
    mode === "group" ? { ...room, group: { title: "Night", members: [] } } : room,
  )
  dispose = tavern.mount(root, {} as ToolContext)
  await tick()
  expect(service.TavernPackCardSources).not.toHaveBeenCalled()
  q(".tavern-pack-card-open").click()
  await tick()
  expect(dialog().open).toBe(true)
}
afterEach(() => {
  dispose?.()
  document.body.replaceChildren()
  vi.useRealTimers()
  vi.resetAllMocks()
})

it("requires consent for the entire manifest cast and rechecks its size before saving", async () => {
  service.TavernPackCardSources.mockResolvedValue({ ...source, offers: [cast] })
  await open()
  expect(dialog().textContent).toContain("清单角色 · 2（必需）")
  expect(dialog().textContent).toContain("成员自带的世界书和深度提示")
  expect(dialog().textContent).toContain("不包含已创建角色的本地修改")
  expect(check().disabled).toBe(true)
  choices()[0].click()
  service.TavernPreviewPackCard.mockResolvedValueOnce({ ...preview, cast: 1 })
  check().click()
  await tick()
  expect(save().disabled).toBe(true)
  expect(service.TavernExportPackCard).not.toHaveBeenCalled()
  q(".tavern-pack-card-reload").click()
  await tick()
  expect(choices()[0].checked).toBe(false)
  choices()[0].click()
  service.TavernPreviewPackCard.mockResolvedValueOnce({ ...preview, cast: 2 })
  check().click()
  await tick()
  expect(dialog().querySelector(".tool-list")?.textContent).toContain("清单角色 · 2")
  expect(dialog().innerHTML).not.toContain("private-")
  save().click()
  await tick()
  expect(service.TavernExportPackCard).toHaveBeenCalledExactlyOnceWith(
    {
      cardId: "private-card",
      chatId: "",
      sourceId: source.sourceId,
      resourceIds: [cast.id],
      copyCardMedia: false,
    },
    preview.previewId,
  )
})

it("selects a shared image once and requires all member images plus the roster before export", async () => {
  service.TavernPackCardSources.mockResolvedValue({ ...source, offers: [shared, portrait, cast] })
  await open()
  expect(dialog().textContent).toContain("全局玩法包 · 背景与清单角色共用的图片（必需）")
  expect(dialog().textContent).toContain("角色玩法包 · 清单角色图片（必需）")
  expect(dialog().innerHTML).not.toContain("private-")
  expect(q(".tavern-pack-card-media")).toBeNull()
  service.TavernPreviewPackCard.mockResolvedValueOnce({ ...preview, images: 3, cast: 2 })
  for (const input of choices()) input.click()
  check().click()
  await tick()
  expect(choices()).toHaveLength(0)
  expect(save().disabled).toBe(true)
  q(".tavern-pack-card-reload").click()
  await tick()
  for (const input of choices()) {
    expect(check().disabled).toBe(true)
    input.click()
  }
  service.TavernPreviewPackCard.mockResolvedValue({ ...preview, images: 2, cast: 2 })
  check().click()
  await tick()
  expect(dialog().querySelector(".tool-list")?.textContent).toContain("图片 2 张")
  expect(save().disabled).toBe(false)
  choices()[1].click()
  expect(save().disabled).toBe(true)
  expect(check().disabled).toBe(true)
  choices()[1].click()
  check().click()
  await tick()
  save().click()
  await tick()
  expect(service.TavernExportPackCard).toHaveBeenCalledExactlyOnceWith(
    {
      cardId: "private-card",
      chatId: "",
      sourceId: source.sourceId,
      resourceIds: [shared.id, portrait.id, cast.id],
      copyCardMedia: false,
    },
    preview.previewId,
  )
})

it("requires separate chat, required asset and card image consent, then saves exactly the reviewed resources", async () => {
  await open()
  expect(service.TavernPackCardSources).toHaveBeenCalledExactlyOnceWith("private-card", "")
  expect(scope().checked).toBe(false)
  expect(q(".tavern-pack-card-media")).toBeNull()
  choices()[0].click()
  service.TavernPackCardSources.mockResolvedValue(chatSource)
  scope().click()
  await tick()
  expect(service.TavernPackCardSources).toHaveBeenLastCalledWith("private-card", room.id)
  expect([...choices()].every(x => !x.checked)).toBe(true)
  expect(check().disabled).toBe(true)
  // Existing background-only offers have no imageUse metadata.
  expect(dialog().textContent).toContain("对话玩法包 · 图片（必需）")
  choices()[2].click()
  check().click()
  expect(service.TavernPreviewPackCard).not.toHaveBeenCalled()
  q(".tavern-pack-card-media").click()
  expect(check().disabled).toBe(false)
  choices()[1].click()
  choices()[0].click()
  service.TavernPreviewPackCard.mockResolvedValue({
    ...preview,
    definitions: 2,
    books: 1,
    entries: 3,
    regexes: 2,
    images: 2,
  })
  check().click()
  await tick()
  const request = {
    cardId: "private-card",
    chatId: room.id,
    sourceId: chatSource.sourceId,
    resourceIds: [book.id, regex.id, image.id],
    copyCardMedia: true,
  }
  expect(service.TavernPreviewPackCard).toHaveBeenCalledExactlyOnceWith(request)
  expect(dialog().textContent).toContain("世界书 1 本 · 条目 3 条")
  expect(dialog().textContent).toContain("正则规则 2 条 · 图片 2 张")
  expect(dialog().innerHTML).not.toContain("private-")
  expect(service.TavernExportPackCard).not.toHaveBeenCalled()
  service.TavernExportPackCard.mockResolvedValueOnce(false)
  save().click()
  save().click()
  scope().click()
  await tick()
  expect(service.TavernExportPackCard).toHaveBeenCalledExactlyOnceWith(request, preview.previewId)
  expect(scope().checked).toBe(true)
  expect(dialog().textContent).toContain("已取消。")
  save().click()
  await tick()
  expect(service.TavernExportPackCard).toHaveBeenCalledTimes(2)
  expect(dialog().textContent).toContain("角色卡已导出")
  expect(save().disabled).toBe(true)
  expect(service.TavernExportCard).not.toHaveBeenCalled()
})

it.each(["none", "group"] as const)("exports definitions alone with no chat binding option for %s", async mode => {
  service.TavernPackCardSources.mockResolvedValue({ ...source, offers: null })
  await open(mode)
  expect(scope()).toBeNull()
  if (mode === "group") expect(dialog().textContent).toContain("群聊只使用")
  check().click()
  await tick()
  expect(service.TavernPreviewPackCard).toHaveBeenCalledExactlyOnceWith({
    cardId: "private-card",
    chatId: "",
    sourceId: source.sourceId,
    resourceIds: [],
    copyCardMedia: false,
  })
  expect(save().disabled).toBe(false)
})

it("allows a book-only export and discards the preview on any selection change", async () => {
  service.TavernPackCardSources.mockResolvedValue({ ...source, definitions: 0 })
  service.TavernPreviewPackCard.mockResolvedValue({ ...preview, definitions: 0, books: 1, entries: 3 })
  await open()
  expect(check().disabled).toBe(true)
  choices()[0].click()
  check().click()
  await tick()
  expect(save().disabled).toBe(false)
  choices()[0].click()
  save().click()
  expect(service.TavernExportPackCard).not.toHaveBeenCalled()
  expect(dialog().textContent).not.toContain("世界书 1 本")
})

it("ignores a late chat source and a late preview after changing scope or selection", async () => {
  await open()
  let resolve!: (v: unknown) => void
  service.TavernPackCardSources.mockReturnValueOnce(new Promise(r => (resolve = r)))
  scope().click()
  scope().click()
  await tick()
  resolve(chatSource)
  await tick()
  expect(choices().length).toBe(2)
  expect(q(".tavern-pack-card-media")).toBeNull()
  service.TavernPreviewPackCard.mockReturnValueOnce(new Promise(r => (resolve = r)))
  check().click()
  choices()[0].click()
  resolve(preview)
  await tick()
  expect(save().disabled).toBe(true)
  expect(dialog().textContent).not.toContain("确认有权分享")
  expect(check().disabled).toBe(false)
})

it("rejects unknown or wrong-scope metadata and hides raw file errors on reload", async () => {
  service.TavernPackCardSources.mockResolvedValueOnce({ ...source, offers: [book, image] })
    .mockResolvedValueOnce({ ...source, offers: [{ ...book, kind: "private-unsupported" }] })
    .mockResolvedValueOnce({ ...source, offers: [{ ...book, entries: "private-path" }] })
    .mockResolvedValueOnce({ ...source, offers: [book, book] })
    .mockResolvedValueOnce({ ...source, offers: [{ ...shared, imageUse: "private-invalid" }] })
    .mockResolvedValueOnce({ ...source, offers: [portrait] })
    .mockResolvedValueOnce({ ...source, offers: [{ ...portrait, required: false }, cast] })
    .mockRejectedValueOnce(new Error("/private-file.json"))
  await open()
  for (let n = 0; n < 8; n++) {
    expect(dialog().innerHTML).not.toContain("private-")
    expect(choices().length).toBe(0)
    expect(check().disabled).toBe(true)
    q(".tavern-pack-card-reload").click()
    await tick()
  }
  expect(choices().length).toBe(2)
})

it("requires a fresh review after inconsistent counts or a stale write without falling back to plain export", async () => {
  service.TavernPreviewPackCard.mockResolvedValueOnce({ ...preview, images: 1 })
  service.TavernExportPackCard.mockRejectedValueOnce(new Error("tavern/pack-card-stale"))
  await open()
  check().click()
  await tick()
  expect(save().disabled).toBe(true)
  q(".tavern-pack-card-reload").click()
  await tick()
  check().click()
  await tick()
  save().click()
  await tick()
  expect(service.TavernExportPackCard).toHaveBeenCalledOnce()
  expect(service.TavernExportCard).not.toHaveBeenCalled()
  expect(dialog().textContent).toContain("请重新读取并预览")
  expect(save().disabled).toBe(true)
  expect(choices().length).toBe(0)
})

it("localizes the privacy notice, choices and stable errors in all six languages", async () => {
  try {
    for (const code of Object.keys(languages)) {
      await applyLanguage(code)
      service.TavernPackCardSources.mockClear()
      const bg = { ...image, scope: "global", id: "private-background", imageUse: "background" }
      service.TavernPackCardSources.mockResolvedValueOnce({ ...source, offers: [bg] })
        .mockResolvedValue({ ...source, offers: [regex, shared, portrait, cast] })
      service.TavernPreviewPackCard.mockResolvedValue({ ...preview, images: 2, cast: 2 })
      await open()
      expect(dialog().textContent).toContain(tr("背景图片"))
      q(".tavern-pack-card-reload").click()
      await tick()
      expect(dialog().textContent).toContain(tr("清单角色图片"))
      expect(dialog().textContent).toContain(tr("背景与清单角色共用的图片"))
      expect(dialog().textContent).toContain(tr("所选图片将嵌入导出的角色卡。同一包资源用在多处时只计一张。"))
      for (const input of [...choices()].slice(1)) input.click()
      expect(dialog().textContent).toContain(tr("全局玩法包"))
      expect(dialog().textContent).toContain(tr("正则规则"))
      check().click()
      await tick()
      expect(dialog().textContent).toContain(tr("角色原文、声明和资源可能含私密信息。请确认有权分享后再导出。"))
      for (const reason of ["unsupported", "media", "selection", "stale", "empty"]) {
        const text = tavernError("tavern/pack-card-" + reason, "codes-only")
        expect(text).not.toBe(tr("酒馆操作失败，请检查数据后重试。"))
        if (code !== "zh") expect(text).not.toMatch(/玩法包|此范围|所选资源|必需的图片/)
      }
      dispose?.()
    }
  } finally {
    await applyLanguage("zh")
  }
})
